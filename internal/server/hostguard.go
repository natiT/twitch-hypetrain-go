package server

import (
	"net"
	"net/http"
	"strings"
)

// localHostNames are the only Host header values (port ignored) the server
// answers. OBS and the setup page reach it through one of these.
var localHostNames = map[string]bool{
	"localhost": true,
	"127.0.0.1": true,
	"::1":       true,
}

// requireLocalHost rejects requests addressed to any other host name. A DNS
// rebinding page has its own domain in the Host header even though the
// connection ends up on 127.0.0.1.
func requireLocalHost(next http.Handler) http.Handler {
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if !isLocalHost(request.Host) {
			http.Error(writer, "forbidden host", http.StatusForbidden)
			return
		}
		next.ServeHTTP(writer, request)
	})
}

func isLocalHost(hostHeader string) bool {
	hostName := hostHeader
	if splitHost, _, splitErr := net.SplitHostPort(hostHeader); splitErr == nil {
		hostName = splitHost
	}
	hostName = strings.Trim(hostName, "[]") // "[::1]" without a port
	return localHostNames[strings.ToLower(hostName)]
}
