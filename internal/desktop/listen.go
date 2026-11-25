package desktop

import (
	"net"
	"strconv"
)

// DefaultPort is the app's port unless app.json names another.
const DefaultPort = 7878

// ChooseListener listens on 127.0.0.1:preferred (0 is DefaultPort) and, when
// that port is taken, on a free loopback port. It returns the port used.
func ChooseListener(preferred int) (net.Listener, int, error) {
	if preferred == 0 {
		preferred = DefaultPort
	}
	ln, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(preferred)))
	if err != nil {
		if ln, err = net.Listen("tcp", "127.0.0.1:0"); err != nil {
			return nil, 0, err
		}
	}
	return ln, ln.Addr().(*net.TCPAddr).Port, nil
}
