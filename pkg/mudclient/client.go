package mudclient

import (
	"bufio"
	"bytes"
	"crypto/tls"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net/http"
	"net/http/cookiejar"
	"os"
	"strings"
	"time"

	"github.com/davidseegert/if-lang/pkg/engine"
)

func Run(args []string) {
	flags := flag.NewFlagSet("mud-client", flag.ExitOnError)
	server := flags.String("server", "http://localhost:8080", "Address of the if-mud-server (http:// or https://)")
	timeout := flags.Duration("timeout", 10*time.Second, "Timeout for each HTTP request")
	insecure := flags.Bool("insecure", false, "Skip TLS certificate verification (for self-signed development certificates only)")
	flags.Parse(args)

	if *timeout <= 0 {
		log.Fatalf("Invalid -timeout value %q (use a positive duration such as 10s)", *timeout)
	}

	serverURL := strings.TrimRight(*server, "/")
	if serverURL == "" {
		log.Fatal("Server URL must not be empty")
	}

	jar, err := cookiejar.New(nil)
	if err != nil {
		log.Fatal(err)
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.ResponseHeaderTimeout = *timeout
	if *insecure {
		transport.TLSClientConfig = &tls.Config{InsecureSkipVerify: true} // #nosec G402 -- explicit opt-in dev flag
	}
	client := &http.Client{
		Jar:       jar,
		Timeout:   *timeout,
		Transport: transport,
	}

	fmt.Printf("Connecting to MUD server at %s...\n", serverURL)

	done := make(chan struct{})
	masker := &terminalMasker{}

	go pollOutput(client, serverURL, done, masker)

	readInput(client, serverURL, done, masker)
}

func pollOutput(client *http.Client, serverURL string, done chan struct{}, masker *terminalMasker) {
	ticker := time.NewTicker(200 * time.Millisecond)
	defer ticker.Stop()

	for {
		select {
		case <-done:
			return
		case <-ticker.C:
			resp, err := client.Get(serverURL + "/api/output")
			if err != nil {
				log.Printf("Connection error: %v", err)
				timer := time.NewTimer(time.Second)
				select {
				case <-done:
					timer.Stop()
					return
				case <-timer.C:
				}
				continue
			}

			if resp.StatusCode != http.StatusOK {
				log.Printf("Server returned status: %s", resp.Status)
				resp.Body.Close()
				continue
			}

			var lines []string
			if err := json.NewDecoder(resp.Body).Decode(&lines); err != nil {
				log.Printf("Error decoding response: %v", err)
				resp.Body.Close()
				continue
			}
			resp.Body.Close()

			for _, line := range lines {
				if strings.Contains(line, engine.ProtocolStart+" password_mode "+engine.ProtocolEnd) {
					masker.SetMasked(true)
				}
				fmt.Print(engine.FilterProtocol(line))
			}
		}
	}
}

func readInput(client *http.Client, serverURL string, done chan struct{}, masker *terminalMasker) {
	defer masker.Restore()
	scanner := bufio.NewScanner(os.Stdin)
	for scanner.Scan() {
		if masker.ConsumeMasked() {
			fmt.Println()
		}
		text := scanner.Text()

		payload := map[string]string{"input": text}
		jsonData, _ := json.Marshal(payload)

		resp, err := client.Post(serverURL+"/api/input", "application/json", bytes.NewBuffer(jsonData))
		if err != nil {
			log.Printf("Error sending input: %v", err)
			continue
		}
		if resp.StatusCode != http.StatusOK {
			log.Printf("Server returned status: %s", resp.Status)
		}
		resp.Body.Close()
	}
	if err := scanner.Err(); err != nil {
		log.Printf("Error reading input: %v", err)
	}
	close(done)
}
