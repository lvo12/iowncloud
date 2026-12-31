package main

import (
	"fmt"
	"net"
	"net/http"
	"os"
	"time"
)

// healthURL turns the listen address into the address of /healthz on this machine.
// An empty or wildcard host listens on every interface, so loopback reaches it.
func healthURL(listen string) (string, error) {
	host, port, err := net.SplitHostPort(listen)
	if err != nil {
		return "", err
	}
	switch host {
	case "", "0.0.0.0", "::":
		host = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(host, port) + "/healthz", nil
}

// healthcheck runs "iowncloud healthcheck" for Docker's HEALTHCHECK: it exits 0 when the web
// server on this machine answers /healthz with 200, and 1 otherwise.
func healthcheck(listen string) int {
	u, err := healthURL(listen)
	if err == nil {
		var resp *http.Response
		c := http.Client{Timeout: 3 * time.Second}
		if resp, err = c.Get(u); err == nil {
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return 0
			}
			err = fmt.Errorf("%s answered %s", u, resp.Status)
		}
	}
	fmt.Fprintln(os.Stderr, "healthcheck:", err)
	return 1
}
