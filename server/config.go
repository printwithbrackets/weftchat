package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
)

type Config struct {
	Bind           string
	Port           int
	DataDir        string
	Name           string
	MaxConnections uint
	HealthAddr     string
}

func loadConfig() Config {
	home, _ := os.UserHomeDir()
	defaultData := filepath.Join(home, ".local", "share", "weftchat", "server")

	cfg := Config{}
	flag.StringVar(&cfg.Bind, "bind", "0.0.0.0", "address to bind the UDP socket to")
	flag.IntVar(&cfg.Port, "port", 9100, "UDP port to listen on")
	flag.StringVar(&cfg.DataDir, "data", defaultData, "directory for the database and server key")
	flag.StringVar(&cfg.Name, "name", "weftchat", "server name shown to clients")
	flag.UintVar(&cfg.MaxConnections, "max-connections", 512, "maximum simultaneous connections")
	flag.StringVar(&cfg.HealthAddr, "health", "127.0.0.1:9101", "address for the /healthz HTTP endpoint (empty disables it)")
	flag.Parse()

	if cfg.Port < 1 || cfg.Port > 65535 {
		fmt.Fprintln(os.Stderr, "weftchat: -port must be 1..65535")
		os.Exit(2)
	}
	if cfg.MaxConnections < 1 || cfg.MaxConnections > 512 {
		fmt.Fprintln(os.Stderr, "weftchat: -max-connections must be 1..512")
		os.Exit(2)
	}
	if v := os.Getenv("WEFTCHAT_PORT"); v != "" && !flagSet("port") {
		if n, err := strconv.Atoi(v); err == nil && n > 0 && n < 65536 {
			cfg.Port = n
		}
	}
	return cfg
}

func flagSet(name string) bool {
	set := false
	flag.Visit(func(f *flag.Flag) {
		if f.Name == name {
			set = true
		}
	})
	return set
}
