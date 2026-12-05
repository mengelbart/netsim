// Package netsim simulates a network path between two sets of NICs in
// process. A Net connects NICs at the left location to NICs at the right
// location through a forward and a backward path of Nodes, such as delay,
// rate limiting or loss nodes. NICs hand out PacketConns, which implement
// net.PacketConn and net.Conn and can be used in place of real UDP sockets.
package netsim
