package web

import (
	"context"
	"net"
	"path/filepath"
	"strings"
	"time"
)

// Answers is whether a daemon answers on the socket at path.
func Answers(path string) bool {
	d := net.Dialer{Timeout: time.Second}
	c, err := d.DialContext(context.Background(), "unix", path)
	if err != nil {
		return false
	}
	_ = c.Close()
	return true
}

// SocketHint names the daemons that answer beside the socket asked for, when that
// one does not: the usual cause is a daemon run for another portfolio
// (guppi --portfolio oss watch). "" when there is nothing to suggest.
func SocketHint(socket string) string {
	if Answers(socket) {
		return ""
	}
	matches, _ := filepath.Glob(filepath.Join(filepath.Dir(socket), "guppi-*.sock"))
	var found []string
	for _, m := range matches {
		if m == socket || !Answers(m) {
			continue
		}
		name := strings.TrimSuffix(strings.TrimPrefix(filepath.Base(m), "guppi-"), ".sock")
		found = append(found, "--portfolio "+name)
	}
	switch len(found) {
	case 0:
		return ""
	case 1:
		return "a daemon answers for another portfolio: start guppi web with " + found[0]
	}
	return "daemons answer for other portfolios: start guppi web with one of " + strings.Join(found, ", ")
}
