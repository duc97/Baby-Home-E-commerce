package handler_test

import (
	"context"
	"io"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"

	"connectrpc.com/connect"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/authn"
	userv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/user/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/user/v1/userv1connect"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/user/internal/handler"
)

func TestEveryProcedureHasAnAllowEntry(t *testing.T) {
	procs := authn.Procedures(userv1.File_user_v1_user_proto.Services().ByName("UserService"))
	if len(procs) < 2 {
		t.Fatalf("only %d procedures found: the descriptor walk is broken", len(procs))
	}
	for _, p := range procs {
		want := "gateway"
		switch p {
		case userv1connect.UserServiceGetCheckoutAddressProcedure:
			want = "order" // the one call order makes, for the shopper whose token it forwards
		case userv1connect.UserServiceGetNotificationContactProcedure:
			want = "notification" // names an account by id: only notification, when it sends
		}
		if got := handler.Allow[p]; len(got) != 1 || got[0] != want {
			t.Errorf("%s: allowed for %v, want only %s", p, got, want)
		}
	}
	if len(handler.Allow) != len(procs) {
		t.Errorf("%d entries for %d procedures", len(handler.Allow), len(procs))
	}
}

// Without the gateway's service token nobody can call user: closes B4.1's forged client_ip gap.
func TestOtpCallsNeedTheGatewaysServiceToken(t *testing.T) {
	seed := strings.Repeat("0a", 32)
	pub, _ := authn.PublicKeyHex(seed)
	ic, err := authn.NewServiceVerifier("user", "gateway:"+pub, handler.Allow, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(mount(fake{}, connect.WithInterceptors(ic)))
	t.Cleanup(srv.Close)
	gateway, _ := authn.NewServiceSigner("gateway", seed)
	other, _ := authn.NewServiceSigner("gateway", strings.Repeat("0b", 32))

	for name, tc := range map[string]struct {
		ic   []connect.Interceptor
		want connect.Code
	}{
		"no token":            {nil, connect.CodeUnauthenticated},
		"a forged gateway":    {[]connect.Interceptor{other.To("user")}, connect.CodeUnauthenticated},
		"a token for catalog": {[]connect.Interceptor{gateway.To("catalog")}, connect.CodeUnauthenticated},
		"the gateway":         {[]connect.Interceptor{gateway.To("user")}, 0},
	} {
		c := userv1connect.NewUserServiceClient(srv.Client(), srv.URL, connect.WithInterceptors(tc.ic...))
		// a fresh request each time: the client interceptor writes its header into the request it is given
		_, err := c.RequestOtp(context.Background(), connect.NewRequest(&userv1.RequestOtpRequest{Phone: "0901000001", ClientIp: "198.51.100.9", Mode: userv1.AuthMode_AUTH_MODE_LOGIN}))
		if tc.want == 0 && err != nil || tc.want != 0 && connect.CodeOf(err) != tc.want {
			t.Errorf("%s: %v, want %v", name, err, tc.want)
		}
	}
}
