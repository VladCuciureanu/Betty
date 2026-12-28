// Package iobtchannel opens macOS IOBluetooth L2CAP and RFCOMM channels for
// driver host calls. Both kinds of channel buffer what arrives the same way
// and are read, written and closed by one ID, so the l2cap and rfcomm hosts
// differ only in how they open one.
package iobtchannel
