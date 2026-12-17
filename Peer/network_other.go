//go:build !darwin

package peer

import (
	"github.com/pion/transport/v5"
	"github.com/pion/transport/v5/stdnet"
)

func screenNetwork(base *stdnet.Net) transport.Net { return base }
