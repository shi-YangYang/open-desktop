// Package relay defines the transport contract shared by clients and the gateway.
package relay

// Protocol identifies clients that use one ordered WebSocket for the whole session.
const Protocol = "open-desktop.relay.v1"

// ViewerLeftHeader distinguishes a viewer's clean exit from a revoked room.
// It accompanies a terminal HTTP 410, never an authorization to join.
const ViewerLeftHeader = "X-Open-Desktop-Viewer-Left"
