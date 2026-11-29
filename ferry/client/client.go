package client

import (
	auth "github.com/uddinArsalan/ferry-proto/auth"
	group "github.com/uddinArsalan/ferry-proto/group"
	peer "github.com/uddinArsalan/ferry-proto/peer"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
)

type GRPCClient struct {
	conn *grpc.ClientConn
}

func NewGRPCClient(serverAddr string, unaryInterceptor grpc.UnaryClientInterceptor) (*GRPCClient, error) {
	creds, err := credentials.NewClientTLSFromFile("../certs/ferry.crt", "localhost")
	if err != nil {
		return nil, err
	}

	conn, err := grpc.NewClient(serverAddr, grpc.WithTransportCredentials(creds), grpc.WithUnaryInterceptor(unaryInterceptor))
	if err != nil {
		return nil, err
	}
	return &GRPCClient{
		conn: conn,
	}, nil
}

// does not depend or user refresh interceptor so can be used independently
func NewAuthClient(serverAddr string) (auth.AuthServiceClient, error) {
	creds, err := credentials.NewClientTLSFromFile("../certs/ferry.crt", "localhost")
	if err != nil {
		return nil, err
	}

	conn, err := grpc.NewClient(serverAddr, grpc.WithTransportCredentials(creds))
	if err != nil {
		return nil, err
	}
	return auth.NewAuthServiceClient(conn), nil
}

func (g *GRPCClient) NewGroupClient() group.GroupServiceClient {
	return group.NewGroupServiceClient(g.conn)
}

func (g *GRPCClient) NewPeerClient() peer.PeerServiceClient {
	return peer.NewPeerServiceClient(g.conn)
}

func (g *GRPCClient) Close() error {
	return g.conn.Close()
}
