// printagent is a tiny helper that runs on the counter computer. The POS web page sends it ESC/POS bytes
// and it prints them on a thermal printer, with no print dialog. It only listens on this computer (127.0.0.1).
package main

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"runtime"
	"time"
)

const version = "1.0.0"
const maxBody = 512 * 1024

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

// cors lets the POS page (https site or localhost) call the agent, including Chrome's private-network check.
func cors(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if origin != "" {
			if !originAllowed(origin) {
				fail(w, http.StatusForbidden, "this website is not allowed to use the print agent")
				return
			}
			h := w.Header()
			h.Set("Access-Control-Allow-Origin", origin)
			h.Set("Vary", "Origin")
			h.Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
			h.Set("Access-Control-Allow-Headers", "Content-Type")
			h.Set("Access-Control-Allow-Private-Network", "true")
			h.Set("Access-Control-Max-Age", "600")
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func status(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "version": version, "os": runtime.GOOS})
}

func printers(w http.ResponseWriter, r *http.Request) {
	list, err := listPrinters()
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"printers": list})
}

type printIn struct {
	Printer string `json:"printer"`
	Data    string `json:"data"`
	Copies  int    `json:"copies"`
}

func sendTCP(addr string, data []byte) error {
	conn, err := net.DialTimeout("tcp", addr, 5*time.Second)
	if err != nil {
		return fmt.Errorf("cannot reach the network printer %s (is it on and on the same network?)", addr)
	}
	defer conn.Close()
	_ = conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
	if _, err := conn.Write(data); err != nil {
		return errors.New("the network printer stopped answering")
	}
	return nil
}

func printJob(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBody*2) // base64 is a third bigger than the bytes
	var in printIn
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		fail(w, http.StatusBadRequest, "invalid request (too big or not JSON)")
		return
	}
	t, err := parseTarget(in.Printer)
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	data, err := base64.StdEncoding.DecodeString(in.Data)
	if err != nil || len(data) == 0 {
		fail(w, http.StatusBadRequest, "nothing to print")
		return
	}
	if len(data) > maxBody {
		fail(w, http.StatusRequestEntityTooLarge, "print job is too big (max 512 KB)")
		return
	}
	if in.Copies < 1 {
		in.Copies = 1
	}
	if in.Copies > 5 {
		in.Copies = 5
	}
	for i := 0; i < in.Copies; i++ {
		var err error
		if t.Kind == "tcp" {
			err = sendTCP(t.Addr, data)
		} else {
			err = printSpooler(t.Addr, data)
		}
		if err != nil {
			fail(w, http.StatusBadGateway, err.Error())
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "copies": in.Copies})
}

func main() {
	def := os.Getenv("PRINT_AGENT_ADDR")
	if def == "" {
		def = "127.0.0.1:9101"
	}
	addr := flag.String("addr", def, "address to listen on (must be this computer)")
	flag.Parse()

	host, _, err := net.SplitHostPort(*addr)
	if err != nil {
		log.Fatalf("bad address %q: %v", *addr, err)
	}
	if ip := net.ParseIP(host); host != "localhost" && (ip == nil || !ip.IsLoopback()) {
		log.Fatalf("for safety the print agent only listens on this computer (127.0.0.1), not on %q", host)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /status", status)
	mux.HandleFunc("GET /printers", printers)
	mux.HandleFunc("POST /print", printJob)

	srv := &http.Server{Addr: *addr, Handler: cors(mux), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 60 * time.Second}
	fmt.Printf("POS print agent %s is running.\n", version)
	fmt.Printf("Address: http://%s   (keep this window open, or run it at Windows start)\n", *addr)
	fmt.Println("In the POS open the print settings and choose your printer.")
	if err := srv.ListenAndServe(); err != nil {
		log.Fatal(err)
	}
}
