package domain

import (
	"net"
	"strconv"
	"time"
)

// StatusBoard is the list of game servers the panel keeps up to date in a chat channel
// (Discord), for players who have no access to the panel.
type StatusBoard struct {
	UpdatedAt time.Time
	Servers   []BoardServer
}

type BoardState string

const (
	BoardOnline   BoardState = "online"
	BoardStarting BoardState = "starting" // the container runs but the game does not answer yet
	BoardOffline  BoardState = "offline"
	BoardAsleep   BoardState = "asleep" // auto-pause froze the game; a player joining wakes it
)

// BoardServer is one server of the status board.
type BoardServer struct {
	Name    string
	Game    string // what players need to join: "Fabric 1.21.1" or the modpack's name
	Address string // host:port players connect to; "" when no public host is set
	State   BoardState
	Players *OnlinePlayers // nil unless online
}

// minecraftDefaultPort is left out of connection addresses: clients assume it.
const minecraftDefaultPort = 25565

// ConnectionAddress is what players type to join a server: host and port, IPv6 between
// brackets, the default port left out. An empty host gives "".
func ConnectionAddress(host string, port int) string {
	if host == "" {
		return ""
	}
	if port == minecraftDefaultPort {
		if ip := net.ParseIP(host); ip != nil && ip.To4() == nil {
			return "[" + host + "]"
		}
		return host
	}
	return net.JoinHostPort(host, strconv.Itoa(port))
}
