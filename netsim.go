// Package netsim simulates a network path between two sets of NICs in
// process. A Net connects NICs at the left location to NICs at the right
// location through a forward and a backward path of Nodes. NICs hand out
// PacketConns, which implement net.PacketConn and net.Conn and can be used in
// place of real UDP sockets.
//
// This package defines the Node and Queue interfaces and QueueNode, which
// runs a Queue as a Node. Implementations live in subpackages: delay,
// ratelimit and dualq provide Queues, loss provides a Node.
package netsim
