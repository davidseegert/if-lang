package mudclient

import (
	"bufio"
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net/http"
	"net/http/cookiejar"
	"os"
	"time"

	"seegert.org/interactive-fiction/pkg/engine"
)

func Run(args []string) {
	flags := flag.NewFlagSet("mud-client", flag.ExitOnError)
	server := flags.String("server", "http://localhost:8080", "Address of the if-mud-server")
	flags.Parse(args)

	serverURL := *server

	jar, err := cookiejar.New(nil)
	if err != nil {
		log.Fatal(err)
	}
	client := &http.Client{
		Jar: jar,
	}

	fmt.Printf("Connecting to MUD server at %s...\n", serverURL)

	done := make(chan struct{})

	go pollOutput(client, serverURL, done)

	readInput(client, serverURL, done)
}

func pollOutput(client *http.Client, serverURL string, done chan struct{}) {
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
				time.Sleep(1 * time.Second)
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
				fmt.Print(engine.FilterProtocol(line))
			}
		}
	}
}

func readInput(client *http.Client, serverURL string, done chan struct{}) {
	scanner := bufio.NewScanner(os.Stdin)
	for scanner.Scan() {
		text := scanner.Text()

		payload := map[string]string{"input": text}
		jsonData, _ := json.Marshal(payload)

		resp, err := client.Post(serverURL+"/api/input", "application/json", bytes.NewBuffer(jsonData))
		if err != nil {
			log.Printf("Error sending input: %v", err)
			continue
		}
		resp.Body.Close()
	}
	if err := scanner.Err(); err != nil {
		log.Printf("Error reading input: %v", err)
	}
	close(done)
}
