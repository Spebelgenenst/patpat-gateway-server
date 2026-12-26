// The PatPat gateway relays pats between players of the PatPat Gateway mod, see README.md and PROTOCOL.md.
package main

import (
	"bufio"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
)

const version = "2.0.0"

func main() {
	// Optional directory for config.json and player-list.txt, the current directory by default
	directory := "."
	if len(os.Args) > 1 {
		directory = os.Args[1]
	}
	directory, err := filepath.Abs(directory)
	if err != nil {
		fail(err)
	}

	gateway, err := newGateway(directory, newMojangAPI())
	if err != nil {
		fail(err)
	}
	port, err := gateway.start()
	if err != nil {
		fail(err)
	}

	config := gateway.config()
	logInfo("PatPat gateway %s is listening on port %d, config: %s", version, port, directory)
	logInfo("Players connect with: /patpat-client gateway set <your address>:%d %s", port, config.Password)
	if !config.OnlineMode {
		logWarn("onlineMode is disabled, players can pretend to be somebody else!")
	}
	if config.Password == "" {
		logWarn("There is no password, everybody who knows the address can connect!")
	}

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	go readConsole(gateway, stop)
	<-stop
	gateway.close()
}

// readConsole ends without a console (systemd, docker without -i), the gateway keeps running then.
func readConsole(gateway *gateway, stop chan<- os.Signal) {
	commands := commands{gateway: gateway, print: func(text string) { fmt.Println(text) }}
	scanner := bufio.NewScanner(os.Stdin)
	for scanner.Scan() {
		if strings.EqualFold(strings.TrimSpace(scanner.Text()), "stop") {
			stop <- os.Interrupt
			return
		}
		commands.execute(scanner.Text())
	}
}

func fail(err error) {
	logError("%s", err)
	os.Exit(1)
}
