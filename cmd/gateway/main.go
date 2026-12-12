package main

import (
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"2droundserver/internal/config"
	"2droundserver/internal/game"
	"2droundserver/internal/gateway"
	"2droundserver/internal/proto"
	"2droundserver/internal/store"
)

func main() {
	cfgPath := flag.String("config", "configs/dev.yaml", "config file")
	verbose := flag.Bool("v", true, "log every received and sent command")
	flag.Parse()
	cfg, err := config.Load(*cfgPath)
	if err != nil {
		log.Fatal(err)
	}
	codec, err := cfg.CodecOptions()
	if err != nil {
		log.Fatal(err)
	}
	schema, err := proto.LoadSchema()
	if err != nil {
		log.Fatal(err)
	}
	st, err := store.Open(cfg.DBPath)
	if err != nil {
		log.Fatal(err)
	}
	defer st.Close()

	// The server row is created once; later edits (e.g. from the admin) are kept.
	if err := st.EnsureServer(cfg.DefaultServer()); err != nil {
		log.Fatal(err)
	}
	reportConfig(cfg, st)
	// Sessions that ended while no gateway was running (it was killed or crashed)
	// never got a logout time; give them one so friends do not see them as just left.
	if n, err := st.MarkStaleSessionsOffline(cfg.Gateway.SrvID); err != nil {
		log.Fatal(err)
	} else if n > 0 {
		log.Printf("marked %d roles offline that were left online by a previous run", n)
	}

	logOut, closeLog, err := cfg.OpenLog("gateway")
	if err != nil {
		log.Fatal(err)
	}
	defer closeLog()
	logger := log.New(logOut, "", log.LstdFlags|log.Lmicroseconds)
	gw := &gateway.Server{Schema: schema, Codec: codec, Idle: time.Duration(cfg.Gateway.IdleSeconds) * time.Second,
		LoginTimeout: time.Duration(cfg.Gateway.LoginTimeoutSeconds) * time.Second, MaxConnsPerIP: cfg.Gateway.MaxConnsPerIP, Log: logger, Verbose: *verbose}
	gw.Hub = gateway.NewHub()
	gw.Router = gateway.NewRouter()
	if cfg.Codec.Confirmed {
		startBackground := registerGame(gw, st, cfg)
		startBackground()
	} else {
		logger.Printf("codec.confirmed is false: capture mode, frames are logged but never answered")
	}
	if cfg.Gateway.WSAddr != "" && cfg.Codec.Confirmed {
		mux := http.NewServeMux()
		mux.Handle("/ws", gw.WSHandler(gateway.WSOptions{OriginPatterns: cfg.Gateway.WSOrigins}))
		ws := &http.Server{Addr: cfg.Gateway.WSAddr, Handler: mux, ReadHeaderTimeout: 5 * time.Second, MaxHeaderBytes: 1 << 14}
		go func() {
			if cfg.Gateway.WSTLSCert != "" {
				logger.Printf("websocket (wss) listening on %s/ws", cfg.Gateway.WSAddr)
				logger.Fatal(ws.ListenAndServeTLS(cfg.Gateway.WSTLSCert, cfg.Gateway.WSTLSKey))
			}
			logger.Printf("websocket listening on %s/ws, PLAIN ws: WeChat and Douyin require wss, so put a TLS proxy in front or set gateway.ws_tls_cert/ws_tls_key", cfg.Gateway.WSAddr)
			logger.Fatal(ws.ListenAndServe())
		}()
	}
	ln, err := net.Listen("tcp", cfg.Gateway.TCPAddr)
	if err != nil {
		log.Fatal(err)
	}
	logger.Printf("gateway %s listening on %s", cfg.Gateway.SrvID, ln.Addr())
	// On SIGINT / SIGTERM close every session properly, so each one runs its disconnect
	// hooks (logout time, offline notices, online-time accounting) before the process ends.
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	closed := make(chan struct{})
	stopStats := make(chan struct{})
	statsDone := make(chan struct{})
	go func() {
		game.RunAnalytics(st, gw.Hub, logger, time.Minute, stopStats)
		close(statsDone)
	}()
	go func() {
		s := <-sig
		logger.Printf("%v: closing all sessions", s)
		gw.Close() // returns once every session has ended
		close(stopStats)
		<-statsDone // the last command counts are written
		close(closed)
	}()
	if err := gw.Serve(ln); err != nil {
		log.Fatal(err)
	}
	<-closed // Serve returns as soon as the listener is closed; wait for the sessions
	logger.Printf("gateway stopped")
}

func registerGame(gw *gateway.Server, st *store.Store, cfg *config.Config) func() {
	logger := gw.Log
	friends := &game.FriendService{Store: st, SrvID: cfg.Gateway.SrvID, Hub: gw.Hub, Log: logger}
	friends.Register(gw.Router)
	online := &game.OnlineGiftService{Store: st, Hub: gw.Hub, Log: logger}
	online.Register(gw.Router)
	(&game.CheckinService{Store: st}).Register(gw.Router)
	(&game.GuildService{Store: st, SrvID: cfg.Gateway.SrvID, Hub: gw.Hub, Log: logger}).Register(gw.Router)
	(&game.InviteService{Store: st, SrvID: cfg.Gateway.SrvID, Hub: gw.Hub, Log: logger, Metrics: game.InviteMetricsOf(st)}).Register(gw.Router)
	gw.OnDisconnect = func(s *gateway.Session) { friends.Disconnected(s); online.Disconnected(s); game.RecordLogout(st, s) }
	gw.OnCommand = game.RecordCommand(st)
	chat := &game.ChatService{Store: st, SrvID: cfg.Gateway.SrvID, Hub: gw.Hub, Log: logger, MinInterval: time.Second}
	chat.Register(gw.Router)
	(&game.Login{Store: st, SrvID: cfg.Gateway.SrvID, Hub: gw.Hub, Log: logger, MaxRoles: 3, Friends: friends, OnlineGift: online, Chat: chat, NewRoleFlow: cfg.Gateway.NewRoleFlow, OriginalOnboarding: cfg.Gateway.OriginalOnboarding}).Register(gw.Router)
	mail := &game.MailService{KickAccount: gw.KickAccount, Store: st, SrvID: cfg.Gateway.SrvID, Hub: gw.Hub, Log: logger}
	mail.Register(gw.Router)
	notices := &game.NoticeService{Store: st, Hub: gw.Hub, Log: logger}
	notices.Register(gw.Router)
	mail.Notices = notices
	game.RegisterBag(gw.Router, st)
	game.RegisterUse(gw.Router, st)
	game.RegisterPartner(gw.Router, st)
	game.RegisterQuest(gw.Router, st)
	game.RegisterLooks(gw.Router, st)
	game.RegisterRoleMisc(gw.Router, st)
	game.RegisterShop(gw.Router, st)
	game.RegisterH5Shop(gw.Router, st)
	game.RegisterMarket(gw.Router, st)
	game.RegisterPeerMarket(gw.Router, st)
	game.RegisterArena(gw.Router, st)
	game.RegisterLadder(gw.Router, st)
	game.RegisterElitematch(gw.Router, st)
	game.RegisterArenateam(gw.Router, st, gw.Hub)
	game.RegisterArenamany(gw.Router, st, gw.Hub)
	game.RegisterBarrage(gw.Router)
	game.RegisterGuildMarket(gw.Router, st, gw.Hub)
	game.RegisterPetard(gw.Router, st, gw.Hub)
	champion := game.RegisterArenaChampion(gw.Router, st, gw.Hub)
	crossChampion := game.RegisterCrossChampion(gw.Router, st, gw.Hub)
	game.RegisterStarTower(gw.Router, st)
	game.RegisterAdventure(gw.Router, st)
	game.RegisterPlanesafk(gw.Router, st)
	game.RegisterPlanes(gw.Router, st)
	game.RegisterEmoguoshi(gw.Router, st)
	game.RegisterEndless(gw.Router, st)
	game.RegisterHeaven(gw.Router, st)
	game.RegisterHallows(gw.Router, st)
	game.RegisterExpedition(gw.Router, st)
	game.RegisterMonopoly(gw.Router, st)
	game.RegisterEscort(gw.Router, st)
	game.RegisterPracticeTower(gw.Router, st)
	game.RegisterLimitExercise(gw.Router, st)
	game.RegisterSmashegg(gw.Router, st)
	game.RegisterVoyage(gw.Router, st)
	game.RegisterEncounter(gw.Router, st)
	game.RegisterTrainingcamp(gw.Router, st)
	game.RegisterVedio(gw.Router, st)
	game.RegisterStoneDungeon(gw.Router, st)
	game.RegisterForge(gw.Router, st)
	game.RegisterDramaBattle(gw.Router, st)
	game.RegisterDramaExtras(gw.Router, st)
	game.RegisterDramaMilestones(gw.Router, st)
	game.RegisterRank(gw.Router, st)
	game.RegisterExpTask(gw.Router, st)
	game.RegisterChatShare(gw.Router, st)
	game.RegisterTicket(gw.Router, st)
	game.RegisterLook(gw.Router, st)
	game.RegisterStory(gw.Router, st)
	game.RegisterGuide(gw.Router, st)
	game.RegisterWelfare(gw.Router, st)
	game.RegisterLoginDay(gw.Router, st, cfg.Gateway.SevenDayLogin)
	game.RegisterHolidayConvert(gw.Router, st)
	game.RegisterCrossArena(gw.Router, st)
	game.RegisterSweet(gw.Router, st)
	game.RegisterSkinLottery(gw.Router, st)
	game.RegisterSandybeach(gw.Router, st)
	game.RegisterWhiteDay(gw.Router, st)
	game.RegisterLevGift(gw.Router, st)
	game.RegisterStoneShop(gw.Router, st)
	game.RegisterTreasure(gw.Router, st)
	game.RegisterDaysRank(gw.Router, st)
	game.RegisterRankReward(gw.Router, st)
	game.RegisterCharge(gw.Router, st, cfg.LoginHTTP.PublicBase)
	game.RegisterChargeAcc(gw.Router, st)
	game.RegisterMonthCard(gw.Router, st)
	game.RegisterFirstCharge(gw.Router, st, gw.Hub)
	game.RegisterCycleGifts(gw.Router, st)
	game.RegisterMonthFund(gw.Router, st)
	game.RegisterLimitGift(gw.Router, st)
	game.RegisterLoginInit(gw.Router, st)
	game.RegisterOneCentGift(gw.Router, st)
	game.RegisterDayCharge(gw.Router, st)
	game.RegisterTouchGold(gw.Router, st)
	game.RegisterElement(gw.Router, st)
	game.RegisterRankPartner(gw.Router, st)
	game.RegisterActivityBox(gw.Router, st)
	game.RegisterRecruitHero(gw.Router, st)
	game.RegisterMergeGoal(gw.Router, st)
	game.RegisterGuildWar(gw.Router, st, gw.Hub)
	game.RegisterPrimus(gw.Router, st)
	game.RegisterCrossClosed(gw.Router, st)
	game.RegisterPeak(gw.Router, st)
	game.RegisterH5Trials(gw.Router, st)
	game.RegisterEquipment(gw.Router, st)
	game.RegisterFormation(gw.Router, st)
	game.RegisterFeat(gw.Router, st)
	game.RegisterCompose(gw.Router, st)
	game.RegisterBattle(gw.Router, st)
	game.RegisterElfin(gw.Router, st)
	game.RegisterHomeworld(gw.Router, st)
	game.RegisterHomepet(gw.Router, st)
	if cfg.Gateway.EmptyReplies {
		game.RegisterEmpty(gw.Router, logger) // after the real handlers, which always win
	}
	return func() {
		if cfg.Gateway.AdminAddr != "" { // loopback control endpoint: live mail push
			go func() {
				logger.Printf("control endpoint on %s: %v", cfg.Gateway.AdminAddr, serveControl(cfg.Gateway.AdminAddr, mail.AdminHandler()))
			}()
		}
		go game.WatchActivities(st, gw.Hub, 15*time.Second, time.Now, make(chan struct{}))
		go champion.Run(make(chan struct{}))
		go crossChampion.Run(make(chan struct{}))
		go game.RunPeakPredictions(st, cfg.Gateway.SrvID, logger, make(chan struct{}))
	}
}

// The control API is exclusively for local service-to-service requests.
func serveControl(addr string, handler http.Handler) error {
	host, _, err := net.SplitHostPort(addr)
	if err != nil || !(host == "localhost" || net.ParseIP(host).IsLoopback()) {
		return fmt.Errorf("gateway.admin_addr must be a loopback address")
	}
	guard := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, err := net.SplitHostPort(r.Host)
		if err != nil {
			host = r.Host
		}
		remoteHost, _, err := net.SplitHostPort(r.RemoteAddr)
		if err != nil {
			remoteHost = r.RemoteAddr
		}
		if !net.ParseIP(remoteHost).IsLoopback() || !(host == "localhost" || net.ParseIP(host).IsLoopback()) || r.Header.Get("Origin") != "" || r.Header.Get("Sec-Fetch-Site") == "cross-site" {
			http.Error(w, "local service requests only", http.StatusForbidden)
			return
		}
		handler.ServeHTTP(w, r)
	})
	srv := &http.Server{Addr: addr, Handler: guard, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second}
	return srv.ListenAndServe()
}

// reportConfig logs the settings that contradict each other (see config.Check).
func reportConfig(cfg *config.Config, st *store.Store) {
	var row *store.Server
	if srv, err := st.Server(cfg.Gateway.SrvID); err == nil {
		row = srv
	}
	for _, f := range cfg.Check(row) {
		log.Printf("config: %s", f)
	}
}
