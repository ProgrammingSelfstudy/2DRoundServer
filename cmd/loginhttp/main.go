package main

import (
	"flag"
	"log"
	"net/http"
	"time"

	"2droundserver/internal/config"
	"2droundserver/internal/login"
	"2droundserver/internal/store"
)

func main() {
	cfgPath := flag.String("config", "configs/dev.yaml", "config file")
	flag.Parse()
	cfg, err := config.Load(*cfgPath)
	if err != nil {
		log.Fatal(err)
	}
	st, err := store.Open(cfg.DBPath)
	if err != nil {
		log.Fatal(err)
	}
	defer st.Close()
	go func() {
		tick := time.NewTicker(15 * time.Minute)
		defer tick.Stop()
		for {
			if err := st.PruneLoginTokens(); err != nil {
				log.Printf("expired tokens: %v", err)
			}
			<-tick.C
		}
	}()
	if err := st.EnsureServer(cfg.DefaultServer()); err != nil {
		log.Fatal(err)
	}
	logOut, closeLog, err := cfg.OpenLog("loginhttp")
	if err != nil {
		log.Fatal(err)
	}
	defer closeLog()
	s := &login.Server{Store: st, Cfg: cfg, Log: log.New(logOut, "", log.LstdFlags|log.Lmicroseconds)}
	s.Log.Printf("login http listening on %s", cfg.LoginHTTP.Addr)
	srv := &http.Server{
		Addr: cfg.LoginHTTP.Addr, Handler: s.Handler(), MaxHeaderBytes: 64 << 10,
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 30 * time.Second,
		WriteTimeout: 60 * time.Second, IdleTimeout: 60 * time.Second,
	}
	log.Fatal(srv.ListenAndServe())
}
