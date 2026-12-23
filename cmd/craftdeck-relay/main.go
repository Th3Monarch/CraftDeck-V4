// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Manuel Guia (Th3Monarch) <craftdeckv4@gmail.com>

package main

import (
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/connect"
)

func main() {
	dir := flag.String("dir", "./public-node", "Directory containing relay.crt, relay.key, and session.token")
	bind := flag.String("bind", "0.0.0.0", "Bind address for control and forwarded game ports")
	port := flag.Int("port", connect.DefaultRelayPort, "TLS 1.3 control port")
	allow := flag.String("allow", "25565,19132", "Comma-separated allowed game ports (include 19133 when using Geyser transport=both)")
	maxTCP := flag.Int("max-tcp", connect.DefaultMaxRelayTCPConns, "Maximum concurrent forwarded TCP connections")
	maxUDP := flag.Int("max-udp", connect.DefaultMaxRelayUDPSessions, "Maximum concurrent tracked UDP client sessions")
	controlCIDR := flag.String("control-cidr", "", "Optional CIDR allowed to connect to the TLS control port (e.g. 203.0.113.5/32)")
	statsInterval := flag.Duration("stats-interval", 60*time.Second, "Interval for printing anonymized channel counters (0 disables periodic output)")
	initLabIP := flag.String("init-lan-lab-ip", "", "Generate LAN-only laboratory TLS 1.3 profiles for this RFC 1918 or 127.0.0.1 IP and exit")
	initLabOut := flag.String("init-lan-lab-out", "./lan-lab-relay", "Output directory for -init-lan-lab-ip (must not already exist)")
	flag.Parse()

	var allowedPorts []int
	for _, tok := range strings.Split(*allow, ",") {
		p, err := strconv.Atoi(strings.TrimSpace(tok))
		if err != nil || p <= 0 || p > 65535 {
			fmt.Fprintf(os.Stderr, "invalid port in -allow: %q\n", tok)
			os.Exit(1)
		}
		allowedPorts = append(allowedPorts, p)
	}

	if strings.TrimSpace(*initLabIP) != "" {
		res, err := connect.ProvisionRelayProfilesForLab(*initLabIP, *port, connect.RequiredPorts(connect.EditionCrossplay, connect.DefaultJavaPort, connect.DefaultBedrockPort, connect.TransportNetherNet), *initLabOut)
		if err != nil {
			fmt.Fprintf(os.Stderr, "failed to provision LAN lab profiles: %v\n", err)
			os.Exit(1)
		}
		fmt.Printf("LABORATORIO LAN — NO VALIDA INTERNET NI RESUELVE CGNAT\n")
		fmt.Printf("Perfiles creados en: %s\n", res.RootDir)
		fmt.Printf("Nodo local: %s\n", res.PublicNodeDir)
		fmt.Printf("Cliente host: %s (copia solo ca.crt y session.token a otra maquina, NUNCA session.token.dpapi)\n", res.HostPCDir)
		fmt.Printf("Certificado valido hasta: %s\n", res.CertExpiresAt.UTC().Format(time.RFC3339))
		return
	}

	srv := connect.NewNativeRelayServer(*dir, *bind, *port, allowedPorts, nil)
	srv.SetLimits(*maxTCP, *maxUDP)
	if err := srv.SetAllowedControlCIDR(*controlCIDR); err != nil {
		fmt.Fprintf(os.Stderr, "invalid -control-cidr: %v\n", err)
		os.Exit(1)
	}
	if err := srv.Start(); err != nil {
		fmt.Fprintf(os.Stderr, "failed to start craftdeck-relay: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf(
		"%s craftdeck-relay listening on %s (TLS 1.3, allowed ports: %v, maxTCP: %d, maxUDP: %d)\n",
		time.Now().UTC().Format(time.RFC3339), srv.ControlAddr(), allowedPorts, *maxTCP, *maxUDP,
	)

	stopStats := make(chan struct{})
	if *statsInterval > 0 {
		go func() {
			t := time.NewTicker(*statsInterval)
			defer t.Stop()
			for {
				select {
				case <-stopStats:
					return
				case <-t.C:
					st := srv.Stats()
					fmt.Printf(
						"%s stats hosts=%d tcp_active=%d tcp_accepted=%d tcp_limit=%d tcp_in_B=%d tcp_out_B=%d udp_active=%d udp_in=%d udp_out=%d udp_limit=%d\n",
						time.Now().UTC().Format(time.RFC3339),
						st.ActiveHostSessions,
						st.TCPActiveConns, st.TCPConnsAccepted, st.TCPRejectedLimit, st.TCPBytesIn, st.TCPBytesOut,
						st.ActiveUDPSessions, st.UDPDatagramsIn, st.UDPDatagramsOut, st.UDPRejectedLimit,
					)
				}
			}
		}()
	}

	stopReload := startTokenReloadListener(srv)
	defer stopReload()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	<-sigCh
	close(stopStats)
	st := srv.Stats()
	fmt.Printf(
		"%s shutting down craftdeck-relay (tcp_accepted=%d tcp_in_B=%d tcp_out_B=%d udp_in=%d udp_out=%d tcp_limit=%d udp_limit=%d)\n",
		time.Now().UTC().Format(time.RFC3339),
		st.TCPConnsAccepted, st.TCPBytesIn, st.TCPBytesOut, st.UDPDatagramsIn, st.UDPDatagramsOut, st.TCPRejectedLimit, st.UDPRejectedLimit,
	)
	srv.Stop()
}
