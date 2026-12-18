package main

import (
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	godebug "runtime/debug"
	"strconv"
	"strings"
	"time"

	_ "github.com/wlynxg/anet"
	"universal-bypass-tool/socks5"
	"universal-bypass-tool/transport"
	"universal-bypass-tool/transport/avito"
	"universal-bypass-tool/transport/bitrix24"
	"universal-bypass-tool/transport/cupsonline"
	"universal-bypass-tool/transport/mailru"
	"universal-bypass-tool/transport/oneme"
	"universal-bypass-tool/transport/yandex"
	"universal-bypass-tool/tunnel"
	"universal-bypass-tool/utils"
)

var (
	globalDocUrl string
	maxToken     string
	maxUid       string
)

func main() {
	//os.Setenv("GODEBUG", "netdns=go")
	fmt.Print("written by p1neappleXpress\n")

	exitNode := flag.Bool("exit-node", false, "Run as exit node (needs root)")
	client := flag.Bool("client", false, "Run as client")
	debug := flag.Bool("debug", false, "Enable verbose debug logging")
	socksAddr := flag.String("socks5", ":1080", "SOCKS5 address")
	tunDevice := flag.String("tun", "", "Linux only: client mode over an existing TUN device (raw IP, same framing as the Android client; needs an l3 exit node)")
	transportType := flag.String("transport", "yandex", "Transport type (yandex, volga, boards, oneme, mailru, avito, cups, telemost, bitrix24)")
	codec := flag.String("codec", "batched", "Codec: batched (default, zstd+coalescing) or legacy (per-packet LZ4)")
	flag.StringVar(&globalDocUrl, "url", "", "Document URL. Required for Yandex/Mailru Docs transport")
	urlFile := flag.String("url-file", "", "Read the document URL from a file")
	encryptionKey := flag.String("encryption-key", "", "Optional: AES-256-GCM transport encryption key")
	encryptionKeyFile := flag.String("encryption-key-file", "", "Optional: read AES-256-GCM transport encryption key from file")
	flag.StringVar(&maxToken, "maxToken", "", "MAX Web token. If u use MAX transport")
	flag.StringVar(&maxUid, "maxUid", "", "MAX call user id. If u use MAX transport")
	localIP := flag.String("local-ip", "", "Exit node egress IP (use a dedicated alias IP so the RST-drop rule can be scoped with -s)")
	mode := flag.String("mode", "l4", "Exit-node mode: l4 (default, user-space forwarder) or l3 (kernel raw socket)")
	warpProxy := flag.String("warp-proxy", "", "WARP/SOCKS5 proxy for client exit traffic in L4 mode (e.g. 127.0.0.1:40000 or user:pass@host:port)")
	socksProxy := flag.String("socks-proxy", "", "SOCKS5/HTTP proxy for transport signaling (e.g. 127.0.0.1:40000 or user:pass@host:port)")
	cookiesFile := flag.String("cookies", "", "Optional: Netscape cookies.txt file (for Yandex Volga or Mail.ru)")
	cookiesFileAlias := flag.String("cookies-file", "", "Optional: alias for --cookies")
	flag.Parse()

	if *mode == "" {
		*mode = "l4"
	}

	exitMode, err := tunnel.ParseExitMode(*mode)
	if err != nil {
		log.Fatalf("--mode: %v", err)
	}

	if *localIP != "" {
		tunnel.SetLocalIP(*localIP)
	}

	warpVal := strings.TrimSpace(*warpProxy)
	if warpVal == "" {
		if env := os.Getenv("OLCRTC_WARP_PROXY"); env != "" {
			warpVal = strings.TrimSpace(env)
		} else if env := os.Getenv("WARP_PROXY"); env != "" {
			warpVal = strings.TrimSpace(env)
		}
	}
	if warpVal != "" {
		if err := tunnel.SetWarpProxy(warpVal); err != nil {
			log.Fatalf("Configure warp-proxy: %v", err)
		}
	}

	socksVal := strings.TrimSpace(*socksProxy)
	if socksVal == "" {
		if env := os.Getenv("OLCRTC_SOCKS_PROXY"); env != "" {
			socksVal = strings.TrimSpace(env)
		} else if env := os.Getenv("SOCKS_PROXY"); env != "" {
			socksVal = strings.TrimSpace(env)
		}
	}
	if socksVal != "" {
		if err := utils.SetSignalingProxy(socksVal); err != nil {
			log.Fatalf("Configure socks-proxy: %v", err)
		}
		pURL := socksVal
		if !strings.Contains(pURL, "://") {
			pURL = "socks5://" + pURL
		}
		os.Setenv("ALL_PROXY", pURL)
		os.Setenv("HTTP_PROXY", pURL)
		os.Setenv("HTTPS_PROXY", pURL)
		os.Setenv("all_proxy", pURL)
		os.Setenv("http_proxy", pURL)
		os.Setenv("https_proxy", pURL)
	}

	if codecEnv := strings.TrimSpace(os.Getenv("OLCRTC_OPENFLUX_CODEC")); codecEnv != "" {
		*codec = codecEnv
	} else if codecEnv := strings.TrimSpace(os.Getenv("OLCRTC_CODEC")); codecEnv != "" {
		*codec = codecEnv
	} else if codecEnv := strings.TrimSpace(os.Getenv("OPENFLUX_CODEC")); codecEnv != "" {
		*codec = codecEnv
	}

	if *exitNode {
		// Aggressive GC to keep heap tight under load on small VPS
		godebug.SetGCPercent(20)
	}

	if !*exitNode && !*client {
		flag.Usage()
		os.Exit(1)
	}

	if *debug {
		utils.EnableDebug()
	}

	var secret string
	if *encryptionKey != "" && *encryptionKeyFile != "" {
		log.Fatalf("use only one of --encryption-key or --encryption-key-file")
	}
	if *encryptionKey != "" {
		secret = strings.TrimSpace(*encryptionKey)
	} else if *encryptionKeyFile != "" {
		data, err := os.ReadFile(*encryptionKeyFile)
		if err != nil {
			log.Fatalf("Read encryption key file: %v", err)
		}
		secret = strings.TrimSpace(string(data))
	} else if envKey := os.Getenv("OPENFLUX_KEY"); envKey != "" {
		secret = strings.TrimSpace(envKey)
	}

	log.Printf("=== Universal Bypass Tool ===")
	if *exitNode {
		log.Printf("Mode: EXIT NODE (%s)", exitMode.String())
	} else {
		log.Printf("Mode: CLIENT")
	}
	log.Printf("Transport: %s (codec: %s)", *transportType, *codec)

	cookiePath := strings.TrimSpace(*cookiesFile)
	if cookiePath == "" {
		cookiePath = strings.TrimSpace(*cookiesFileAlias)
	}
	if cookiePath == "" {
		if env := os.Getenv("OLCRTC_COOKIES_FILE"); env != "" {
			cookiePath = strings.TrimSpace(env)
		} else if env := os.Getenv("OLCRTC_COOKIES"); env != "" {
			cookiePath = strings.TrimSpace(env)
		} else if env := os.Getenv("OPENFLUX_COOKIES"); env != "" {
			cookiePath = strings.TrimSpace(env)
		}
	}
	// Raw Cookie header for string-based transports (avito, telemost,
	// bitrix24): they take cookies only via constructor, and the
	// LoadCookieFile block below covers just the jar-based ones.
	cookieRaw := loadCookieHeader(cookiePath)
	avitoCookies := loadCookieHeaderForDomain(cookiePath, "avito.ru")
	telemostCookies := loadCookieHeaderForDomain(cookiePath, "yandex.ru")
	b24cookies := loadCookieHeaderForDomain(os.Getenv("B24_COOKIES"), "bitrix")
	if b24cookies == "" {
		b24cookies = loadCookieHeaderForDomain(cookiePath, "bitrix")
	}

	config := transport.DefaultConfig()
	var inner transport.Transport

	switch *transportType {
	case "vyandex", "volga":
		var err error
		globalDocUrl, err = readRequiredOption(globalDocUrl, *urlFile, "document URL")
		if err != nil {
			log.Fatal(err)
		}
		inner = yandex.NewYandexVolgaTransport(globalDocUrl, config)
	case "yandex":
		var err error
		globalDocUrl, err = readRequiredOption(globalDocUrl, *urlFile, "document URL")
		if err != nil {
			log.Fatal(err)
		}
		if strings.Contains(globalDocUrl, "mail.ru") {
			log.Printf("[INFO] Detected Mail.ru document URL, switching to mailru transport")
			inner = mailru.NewMailruDocsTransport(globalDocUrl, config)
		} else if strings.Contains(globalDocUrl, "avito.ru") {
			log.Printf("[INFO] Detected Avito URL, switching to avito transport")
			inner = transport.NewStripedRoomTransport(avito.NewAvitoTransport(globalDocUrl, config, avitoCookies, !*exitNode))
		} else if strings.Contains(globalDocUrl, "cups.online") {
			log.Printf("[INFO] Detected Cups.online URL, switching to cupsonline transport")
			inner = transport.NewStripedRoomTransport(cupsonline.NewCupsonlineTransport(globalDocUrl, config, !*exitNode))
		} else if strings.Contains(globalDocUrl, "telemost.yandex.ru") {
			log.Printf("[INFO] Detected Telemost conference URL, switching to telemost transport")
			inner = yandex.NewStripedTelemostTransport(telemostCookies, globalDocUrl, *exitNode, config)
		} else if strings.Contains(globalDocUrl, "bitrix24") {
			log.Printf("[INFO] Detected Bitrix24 URL, switching to bitrix24 transport")
			inner = bitrix24.NewBitrix24Transport(globalDocUrl, config, b24cookies, os.Getenv("B24_SESSID"), os.Getenv("B24_CHAT_ID"))
		} else if isVolgaDoc(globalDocUrl) {
			log.Printf("[INFO] Detected Volga editor document, switching to vyandex transport")
			inner = yandex.NewYandexVolgaTransport(globalDocUrl, config)
		} else {
			inner = yandex.NewYandexDocsTransport(globalDocUrl, config)
		}
	case "mailru":
		var err error
		globalDocUrl, err = readRequiredOption(globalDocUrl, *urlFile, "document URL")
		if err != nil {
			log.Fatal(err)
		}
		inner = mailru.NewMailruDocsTransport(globalDocUrl, config)
	case "boards", "board":
		// Yandex Boards: the transport has been in this fork since the upstream
		// sync but was never reachable from the CLI, so no instance could run it.
		// It joins a board as a guest with the hash from the share link
		// (https://boards.yandex.ru/whiteboard/?hash=...) and speaks the same
		// batched codec as every other carrier.
		if secret == "" {
			// The board decodes every object value and refuses one carrying a
			// visible IP packet (securityCode NETWORK_TRANSPORT), so a keyless
			// boards session joins as a guest and carries nothing.
			log.Fatalf("boards transport requires an encryption key (--encryption-key, --encryption-key-file, or OPENFLUX_KEY): the board refuses unencrypted IP packets (NETWORK_TRANSPORT)")
		}
		var err error
		globalDocUrl, err = readRequiredOption(globalDocUrl, *urlFile, "board URL")
		if err != nil {
			log.Fatal(err)
		}
		inner = yandex.NewBoardsTransport(globalDocUrl, config)
	case "avito":
		if !*exitNode {
			var err error
			globalDocUrl, err = readRequiredOption(globalDocUrl, *urlFile, "room/code URL")
			if err != nil {
				log.Fatal(err)
			}
		}
		inner = transport.NewStripedRoomTransport(avito.NewAvitoTransport(globalDocUrl, config, avitoCookies, !*exitNode))
	case "cupsonline", "cups":
		if !*exitNode {
			var err error
			globalDocUrl, err = readRequiredOption(globalDocUrl, *urlFile, "room/interview URL")
			if err != nil {
				log.Fatal(err)
			}
		}
		inner = transport.NewStripedRoomTransport(cupsonline.NewCupsonlineTransport(globalDocUrl, config, !*exitNode))
	case "telemost":
		var err error
		globalDocUrl, err = readRequiredOption(globalDocUrl, *urlFile, "Telemost room URL")
		if err != nil {
			log.Fatal(err)
		}
		inner = yandex.NewStripedTelemostTransport(telemostCookies, globalDocUrl, *exitNode, config)
	case "bitrix24", "b24":
		var err error
		globalDocUrl, err = readRequiredOption(globalDocUrl, *urlFile, "Bitrix24 portal URL")
		if err != nil {
			log.Fatal(err)
		}
		inner = bitrix24.NewBitrix24Transport(globalDocUrl, config, b24cookies, os.Getenv("B24_SESSID"), os.Getenv("B24_CHAT_ID"))
	case "oneme":
		uidint, _ := strconv.ParseInt(maxUid, 10, 64)
		inner = oneme.NewOneMeTransport(*exitNode, maxToken, uidint, config)
	default:
		log.Fatalf("Unknown transport type: %s", *transportType)
	}

	if cookiePath != "" {
		type cookieLoader interface {
			LoadCookieFile(string) error
		}
		if cl, ok := inner.(cookieLoader); ok {
			log.Printf("[INFO] Loading cookies from %s...", cookiePath)
			if err := cl.LoadCookieFile(cookiePath); err != nil {
				log.Printf("[WARN] Cookie file %s: %v (continuing without cookies)", cookiePath, err)
			} else {
				log.Printf("[INFO] Cookies loaded successfully from %s", cookiePath)
				// Keep the file in step with the live session. Carriers that rotate
				// their session cookies (Volga does it on nearly every request) turn
				// a restart into a dead login otherwise: the process runs for hours
				// on an in-memory jar that the file never learns about, and the next
				// start re-reads the stale one and exits with "login required".
				// Exit @5 was lost exactly that way on 2026-11-07.
				if cs, ok := inner.(interface{ SaveCookieFile(string) error }); ok {
					if info, statErr := os.Stat(cookiePath); statErr == nil && info.Mode().IsRegular() {
						go func() {
							tick := time.NewTicker(2 * time.Minute)
							defer tick.Stop()
							for range tick.C {
								if err := cs.SaveCookieFile(cookiePath); err != nil {
									utils.Debugf("[COOKIES] cannot refresh %s: %v", cookiePath, err)
									continue
								}
								utils.Debugf("[COOKIES] refreshed %s from the live session", cookiePath)
							}
						}()
					}
				}
			}
		} else if cookieRaw != "" {
			// String-cookie transports (avito/telemost/bitrix24) already got
			// cookies via constructor; nothing more to load.
			utils.Debugf("[INFO] cookies applied via constructor for %s", *transportType)
		} else {
			log.Printf("[WARN] Transport %s does not support loading cookie files", *transportType)
		}
	}

	type roomListObserver interface {
		OnRoomList(func(string))
	}
	if ro, ok := inner.(roomListObserver); ok {
		ro.OnRoomList(func(packed string) {
			if packed == "" {
				return
			}
			fullURL := packed
			switch *transportType {
			case "cupsonline", "cups":
				fullURL = "https://interview.cups.online/live-coding/?rooms=" + packed
			case "avito":
				fullURL = "https://code.avito.ru/?rooms=" + packed
			default:
				if strings.Contains(globalDocUrl, "cups.online") {
					fullURL = "https://interview.cups.online/live-coding/?rooms=" + packed
				} else if strings.Contains(globalDocUrl, "avito.ru") {
					fullURL = "https://code.avito.ru/?rooms=" + packed
				}
			}
			log.Printf("[INFO] Active room URL: %s", fullURL)
			if *exitNode {
				persistRoomURLToEnv(fullURL)
			}
		})
	}

	if secret != "" {
		context := encryptionContext(*transportType, globalDocUrl)
		encrypted, err := transport.NewEncryptedTransport(inner, secret, context, *exitNode)
		if err != nil {
			log.Fatalf("Configure encrypted transport: %v", err)
		}
		inner = encrypted
		log.Printf("Transport encryption: AES-256-GCM enabled")
	}

	var trans transport.Transport
	switch *codec {
	case "legacy":
		log.Printf("Codec: legacy (per-packet LZ4, no batching)")
		trans = transport.NewCompressedTransport(inner)
	case "batched":
		log.Printf("Codec: batched (zstd + coalescing)")
		trans = transport.NewBatchedTransport(inner)
	default:
		log.Fatalf("Unknown codec: %s (want batched|legacy)", *codec)
	}

	if err := trans.Start(); err != nil {
		log.Fatalf("Failed to start transport: %v", err)
	}

	if *exitNode {
		// A node whose every lane is gone cannot recover on its own; let systemd
		// (Restart=on-failure) restart it instead of running on as a zombie.
		transport.ExitOnAllLanesDead(true)
		runExit(trans, exitMode, *localIP)
	} else if *tunDevice != "" {
		// Raw IP over an existing TUN device: the same framing the Android client
		// uses, so the phone's path to an l3 exit can be exercised on a Linux box.
		if err := tunnel.RunTUNClient(trans, *tunDevice); err != nil {
			log.Fatalf("TUN client: %v", err)
		}
	} else {
		runClient(trans, *socksAddr)
	}
}

func encryptionContext(transportType, docURL string) string {
	switch strings.ToLower(strings.TrimSpace(transportType)) {
	case "cups", "cupsonline":
		return "cupsonline"
	case "avito":
		return "avito"
	}
	if strings.Contains(docURL, "cups.online") {
		return "cupsonline"
	}
	if strings.Contains(docURL, "avito.ru") {
		return "avito"
	}
	if docURL != "" {
		return docURL
	}
	return transportType
}

func detectOlcrtcEnvFile() string {
	if p := strings.TrimSpace(os.Getenv("OLCRTC_ENV_FILE")); p != "" {
		return p
	}
	if st := strings.TrimSpace(os.Getenv("OLCRTC_STATUS_FILE")); st != "" {
		// e.g. /run/olcrtc-7/status.json or /run/olcrtc/status.json
		if strings.HasPrefix(st, "/run/olcrtc-") {
			rest := strings.TrimPrefix(st, "/run/olcrtc-")
			if idx := strings.IndexByte(rest, '/'); idx > 0 {
				id := rest[:idx]
				candidate := "/etc/olcrtc/" + id + "/env"
				if _, err := os.Stat(candidate); err == nil {
					return candidate
				}
			}
		} else if strings.HasPrefix(st, "/run/olcrtc/") {
			if _, err := os.Stat("/etc/olcrtc/env"); err == nil {
				return "/etc/olcrtc/env"
			}
		}
	}
	if wd, err := os.Getwd(); err == nil {
		if strings.HasPrefix(wd, "/var/lib/olcrtc-") {
			id := strings.TrimPrefix(wd, "/var/lib/olcrtc-")
			candidate := "/etc/olcrtc/" + id + "/env"
			if _, err := os.Stat(candidate); err == nil {
				return candidate
			}
		} else if wd == "/var/lib/olcrtc" {
			if _, err := os.Stat("/etc/olcrtc/env"); err == nil {
				return "/etc/olcrtc/env"
			}
		}
	}
	return ""
}

func persistRoomURLToEnv(roomURL string) {
	envFile := detectOlcrtcEnvFile()
	if envFile == "" {
		return
	}
	data, err := os.ReadFile(envFile)
	if err != nil {
		return
	}
	lines := strings.Split(string(data), "\n")
	found := false
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "OLCRTC_ROOM_ID=") {
			if trimmed == "OLCRTC_ROOM_ID="+roomURL {
				return
			}
			lines[i] = "OLCRTC_ROOM_ID=" + roomURL
			found = true
			break
		}
	}
	if !found {
		lines = append(lines, "OLCRTC_ROOM_ID="+roomURL)
	}
	out := strings.Join(lines, "\n")
	if !strings.HasSuffix(out, "\n") {
		out += "\n"
	}
	dir := filepath.Dir(envFile)
	tmp, err := os.CreateTemp(dir, ".env-*.tmp")
	if err != nil {
		log.Printf("[WARN] Failed to persist OLCRTC_ROOM_ID to %s: %v", envFile, err)
		return
	}
	tmpName := tmp.Name()
	if _, err := tmp.WriteString(out); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		log.Printf("[WARN] Failed to persist OLCRTC_ROOM_ID to %s: %v", envFile, err)
		return
	}
	if err := tmp.Chmod(0640); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		log.Printf("[WARN] Failed to persist OLCRTC_ROOM_ID to %s: %v", envFile, err)
		return
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		log.Printf("[WARN] Failed to persist OLCRTC_ROOM_ID to %s: %v", envFile, err)
		return
	}
	if err := os.Rename(tmpName, envFile); err != nil {
		_ = os.Remove(tmpName)
		log.Printf("[WARN] Failed to persist OLCRTC_ROOM_ID to %s: %v", envFile, err)
		return
	}
	log.Printf("[INFO] Persisted OLCRTC_ROOM_ID to %s", envFile)
}

func runExit(trans transport.Transport, exitMode tunnel.ExitMode, localIP string) {
	ex, err := tunnel.NewExitNode(trans, exitMode.String())
	if err != nil {
		log.Fatalf("exit node: %v", err)
	}
	log.Printf("Running as EXIT NODE (mode=%s)", ex.Mode())
	if err := ex.Start(); err != nil {
		log.Fatalf("exit start: %v", err)
	}

	if exitMode == tunnel.ExitModeL3 {
		if localIP != "" {
			log.Printf("! Run: sudo iptables -A OUTPUT -s %s -p tcp --tcp-flags RST RST -j DROP", localIP)
		} else {
			log.Printf("! Run: sudo iptables -A OUTPUT -p tcp --tcp-flags RST RST -j DROP")
		}
	}
	select {}
}

func runClient(trans transport.Transport, socksAddr string) {
	log.Printf("Running as CLIENT (SOCKS5 on %s)", socksAddr)
	tun := tunnel.NewTCPTunnel(trans, false)
	socks5Server := socks5.NewSOCKS5Server(socksAddr, tun)
	log.Fatal(socks5Server.Start())
}

func readRequiredOption(value, filename, label string) (string, error) {
	if value != "" && filename != "" {
		return "", fmt.Errorf("use only one of the inline or file options for %s", label)
	}
	if filename != "" {
		data, err := os.ReadFile(filename)
		if err != nil {
			return "", fmt.Errorf("read %s file: %w", label, err)
		}
		value = string(data)
	}
	value = strings.TrimSpace(value)
	if value == "" {
		return "", fmt.Errorf("%s is required", label)
	}
	return value, nil
}

func isVolgaDoc(docURL string) bool {
	// Volga editor is strictly used for /edit/d/ documents
	return strings.Contains(docURL, "/edit/d/")
}

// loadCookieHeader turns a --cookies value into a raw "name=value; ..."
// header. It accepts a Netscape cookies.txt path, a raw header string, or a
// B24_COOKIES-style env value. Returns "" when there is nothing usable.
func loadCookieHeader(value string) string {
	return loadCookieHeaderForDomain(value, "")
}

func loadCookieHeaderForDomain(value, domainFilter string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	if data, err := os.ReadFile(value); err == nil {
		value = string(data)
	}
	domainFilter = strings.ToLower(strings.TrimSpace(domainFilter))
	parse := func(filter string) string {
		seen := make(map[string]struct{})
		parts := make([]string, 0, 8)
		for _, line := range strings.Split(value, "\n") {
			line = strings.TrimSpace(strings.TrimSuffix(line, "\r"))
			lower := strings.ToLower(line)
			if strings.HasPrefix(lower, "#httponly_") {
				line = line[len("#httponly_"):]
			}
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			if fields := strings.Split(line, "\t"); len(fields) >= 7 {
				rawDom := fields[0]
				if strings.HasPrefix(strings.ToLower(rawDom), "#httponly_") {
					rawDom = rawDom[len("#httponly_"):]
				}
				dom := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(rawDom), "."))
				if filter != "" && !strings.Contains(dom, filter) {
					continue
				}
				name, val := strings.TrimSpace(fields[5]), strings.TrimSpace(fields[6])
				if name == "" || val == "" {
					continue
				}
				if _, dup := seen[name]; dup {
					continue
				}
				seen[name] = struct{}{}
				parts = append(parts, name+"="+val)
				continue
			}
			rawLine := line
			if strings.HasPrefix(strings.ToLower(rawLine), "cookie:") {
				rawLine = strings.TrimSpace(rawLine[len("cookie:"):])
			}
			for _, kv := range strings.Split(rawLine, ";") {
				kv = strings.TrimSpace(kv)
				eq := strings.IndexByte(kv, '=')
				if eq <= 0 {
					continue
				}
				name, val := strings.TrimSpace(kv[:eq]), strings.TrimSpace(kv[eq+1:])
				if name == "" || val == "" {
					continue
				}
				if _, dup := seen[name]; dup {
					continue
				}
				seen[name] = struct{}{}
				parts = append(parts, name+"="+val)
			}
		}
		return strings.Join(parts, "; ")
	}
	if domainFilter != "" {
		if filtered := parse(domainFilter); filtered != "" {
			return filtered
		}
	}
	return parse("")
}
