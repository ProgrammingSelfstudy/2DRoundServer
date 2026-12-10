package main

import (
	"bytes"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"

	"2droundserver/internal/admin"
	"2droundserver/internal/config"
	"2droundserver/internal/store"
)

func main() {
	cfgPath := flag.String("config", "configs/dev.yaml", "config file")
	initAdmin := flag.Bool("init-admin", false, "create the first administrator with the password on standard input, then exit")
	flag.Parse()
	cfg, err := config.Load(*cfgPath)
	if err != nil {
		log.Fatal(err)
	}
	if len(cfg.Admin.JWTSecret) < 32 || strings.Contains(strings.ToLower(cfg.Admin.JWTSecret), "change-me") {
		log.Fatal("admin.jwt_secret must be a private random string of at least 32 characters (it signs every admin login)")
	}
	st, err := store.Open(cfg.DBPath)
	if err != nil {
		log.Fatal(err)
	}
	defer st.Close()
	if *initAdmin {
		info, err := os.Stdin.Stat()
		if err != nil || info.Mode()&os.ModeCharDevice != 0 {
			log.Fatal("pipe a password from a private prompt or password manager")
		}
		if err := initFirstAdmin(st, os.Stdin); err != nil {
			log.Fatal(err)
		}
		return
	}
	logOut, closeLog, err := cfg.OpenLog("admin")
	if err != nil {
		log.Fatal(err)
	}
	defer closeLog()
	logger := log.New(logOut, "", log.LstdFlags|log.Lmicroseconds)
	if count, err := st.CountAdmins(); err != nil {
		log.Fatal(err)
	} else if count == 0 {
		logger.Print("no administrator yet; use the local -init-admin command with a private password on standard input")
	}

	gw := cfg.Admin.GatewayURL
	if gw == "" && cfg.Gateway.AdminAddr != "" {
		gw = "http://" + cfg.Gateway.AdminAddr
	}
	s := &admin.Server{Store: st, Secret: []byte(cfg.Admin.JWTSecret), TTL: time.Duration(cfg.Admin.TTLHours) * time.Hour, GatewayURL: gw, Log: logger,
		BackupDir: cfg.BackupDirPath(), BackupKeep: cfg.Admin.BackupKeep}
	go autoBackup(st, cfg.BackupDirPath(), cfg.Admin.BackupKeep, time.Duration(cfg.Admin.BackupEveryHours)*time.Hour, logger)
	srv := &http.Server{
		Addr: cfg.Admin.Addr, Handler: s.Handler(), MaxHeaderBytes: 1 << 16,
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second,
	}
	logger.Printf("admin API listening on %s (gateway control: %q)", cfg.Admin.Addr, gw)
	log.Fatal(srv.ListenAndServe())
}

// initFirstAdmin accepts an operator-selected password through a private pipe.
func initFirstAdmin(st *store.Store, input io.Reader) error {
	b, err := io.ReadAll(io.LimitReader(input, 75))
	if err != nil {
		return err
	}
	pw := bytes.TrimSuffix(bytes.TrimSuffix(b, []byte("\n")), []byte("\r"))
	if len(pw) < 8 || len(pw) > 72 || bytes.ContainsAny(pw, "\r\n") {
		return fmt.Errorf("use a single password of 8 to 72 bytes")
	}
	h, err := bcrypt.GenerateFromPassword(pw, bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	return st.InitializeFirstAdmin(string(h))
}

// autoBackup makes a database backup when the newest one is older than every (also right
// at the start), then keeps checking once a minute. every <= 0 turns it off.
func autoBackup(st *store.Store, dir string, keep int, every time.Duration, logger *log.Logger) {
	if every <= 0 {
		logger.Printf("automatic backups are off (admin.backup_every_hours is 0)")
		return
	}
	for {
		if store.BackupDue(dir, every, time.Now()) {
			path, pruned, err := st.BackupNow(dir, keep)
			if err != nil {
				logger.Printf("backup failed: %v", err)
			} else {
				logger.Printf("backup written: %s (%d old ones removed)", path, pruned)
			}
		}
		time.Sleep(time.Minute)
	}
}
