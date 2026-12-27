// Command api serves the HTTP API.
package main

import (
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"

	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/api"
)

func main() {
	if err := run(os.Getenv); err != nil {
		slog.Error("API stopped", "error", err)
		os.Exit(1)
	}
}

func run(getenv func(string) string) error {
	ln, err := listen(getenv)
	if err != nil {
		return err
	}
	slog.Info("API started", "addr", ln.Addr().String())
	return serve(ln)
}

// listen opens the address in API_ADDR. An empty address is an error, because Go would otherwise
// pick a random port.
func listen(getenv func(string) string) (net.Listener, error) {
	addr := getenv("API_ADDR")
	if addr == "" {
		return nil, errors.New("API_ADDR is not set")
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("open API address: %w", err)
	}
	return ln, nil
}

// serve answers API requests until the listener is closed.
func serve(ln net.Listener) error {
	return http.Serve(ln, api.NewHandler())
}
