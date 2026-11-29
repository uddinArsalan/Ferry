package clientinterceptors

import (
	"context"
	"log"

	"github.com/uddinArsalan/ferry-proto/auth"
	"github.com/uddinArsalan/ferry/keyring"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type refreshInterceptor struct {
	ctx         context.Context
	authClient  auth.AuthServiceClient
	errorLogger *log.Logger
}

func NewRefreshInterceptor(ctx context.Context, errorLogger *log.Logger, authClient auth.AuthServiceClient) refreshInterceptor {
	return refreshInterceptor{
		ctx:         ctx,
		errorLogger: errorLogger,
		authClient:  authClient,
	}
}

func (r *refreshInterceptor) reportError(action string, err error) {
	r.errorLogger.Printf("%s: %v", action, err)
}

func (r *refreshInterceptor) RefreshInterceptor(ctx context.Context, method string, req, reply any, cc *grpc.ClientConn, invoker grpc.UnaryInvoker, opts ...grpc.CallOption) error {
	err := invoker(ctx, method, req, reply, cc, opts...)
	if status.Code(err) != codes.Unauthenticated {
		return err
	}
	if err := r.refreshTokens(); err != nil {
		return err
	}
	return invoker(ctx, method, req, reply, cc, opts...)
}

func (r *refreshInterceptor) refreshTokens() error {
	token, err := keyring.GetTokens()
	if err != nil {
		r.reportError("read saved tokens", err)
		return err
	}
	refreshReq := &auth.RefreshRequest{
		RefreshToken: token.RefreshToken,
	}
	res, err := r.authClient.Refresh(r.ctx, refreshReq)
	if err != nil {
		r.reportError("refresh tokens", err)
		return err
	}
	if err = keyring.SaveToKeyRing(res); err != nil {
		r.reportError("save refreshed tokens", err)
		return err
	}
	return nil
}
