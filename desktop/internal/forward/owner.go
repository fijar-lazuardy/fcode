package forward

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/hex"
	"net"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
)

// ownConnection reports a connection made by a program of this user. One whose
// owner the system does not tell is not.
func ownConnection(c net.Conn) bool {
	client, ok1 := c.RemoteAddr().(*net.TCPAddr)
	server, ok2 := c.LocalAddr().(*net.TCPAddr)
	if !ok1 || !ok2 {
		return false
	}
	owner := -1
	switch runtime.GOOS {
	case "linux":
		for _, path := range []string{"/proc/net/tcp", "/proc/net/tcp6"} {
			if table, err := os.ReadFile(path); err == nil && owner < 0 {
				owner = procOwner(string(table), client, server)
			}
		}
	case "darwin":
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		// Without root it lists this user's programs only. It exits with an error when some row is missing.
		out, _ := exec.CommandContext(ctx, "/usr/sbin/lsof", "-nP", "-iTCP@"+client.String(), "-F", "un").Output()
		owner = lsofOwner(string(out), client, server)
	}
	return owner >= 0 && owner == os.Getuid()
}

// procOwner finds the client's end of a connection in /proc/net/tcp or tcp6,
// whose rows read "sl local_address rem_address st queues timer retransmits uid …".
// It is -1 without one.
func procOwner(table string, client, server *net.TCPAddr) int {
	local, remote := procAddresses(client), procAddresses(server)
	lines := bufio.NewScanner(strings.NewReader(table))
	for lines.Scan() {
		f := strings.Fields(lines.Text())
		if len(f) > 7 && slices.Contains(local, f[1]) && slices.Contains(remote, f[2]) {
			if uid, err := strconv.Atoi(f[7]); err == nil {
				return uid
			}
		}
	}
	return -1
}

// procAddresses writes an address as the tables do: words of four bytes in the
// machine's order, IPv4 also as IPv6 holds it.
func procAddresses(a *net.TCPAddr) []string {
	words := func(ip net.IP) string {
		out := make([]byte, len(ip))
		for i := 0; i < len(ip); i += 4 {
			binary.BigEndian.PutUint32(out[i:], binary.NativeEndian.Uint32(ip[i:]))
		}
		return strings.ToUpper(hex.EncodeToString(out)) + ":" + strings.ToUpper(hex.EncodeToString(binary.BigEndian.AppendUint16(nil, uint16(a.Port))))
	}
	all := []string{words(a.IP.To16())}
	if four := a.IP.To4(); four != nil {
		all = append(all, words(four))
	}
	return all
}

// lsofOwner finds the client's end in what `lsof -F un` prints: a program as
// p<pid> and u<uid>, then each of its sockets as n<local>-><remote>.
func lsofOwner(out string, client, server *net.TCPAddr) int {
	owner := -1
	for line := range strings.Lines(out) {
		line = strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, "p"):
			owner = -1
		case strings.HasPrefix(line, "u"):
			if uid, err := strconv.Atoi(line[1:]); err == nil {
				owner = uid
			}
		case line == "n"+client.String()+"->"+server.String():
			return owner
		}
	}
	return -1
}
