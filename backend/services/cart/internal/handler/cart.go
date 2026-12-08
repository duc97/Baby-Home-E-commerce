// Package handler serves cart.v1.CartService over connect-go: parse, call the service, map the
// result or the error. No business logic.
package handler

import (
	"context"
	"errors"
	"log/slog"

	"connectrpc.com/connect"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/authn"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/postgres"
	cartv1 "github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/cart/v1"
	"github.com/duc97/Baby-Home-E-commerce/backend/libs/proto/gen/go/cart/v1/cartv1connect"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/cart/internal/model"
)

// Allow says which callers may call what (go-common/authn): only the gateway calls cart, for
// the shopper it forwards. Default deny: a procedure missing here is refused for everyone.
var Allow = authn.Allow{
	cartv1connect.CartServiceGetCartProcedure:    {"gateway"},
	cartv1connect.CartServiceAddItemProcedure:    {"gateway"},
	cartv1connect.CartServiceSetItemQtyProcedure: {"gateway"},
	cartv1connect.CartServiceRemoveItemProcedure: {"gateway"},
	cartv1connect.CartServiceMergeCartProcedure:  {"gateway"},

	cartv1connect.CartServiceAddWishlistProcedure:    {"gateway"},
	cartv1connect.CartServiceRemoveWishlistProcedure: {"gateway"},
	cartv1connect.CartServiceListWishlistProcedure:   {"gateway"},
}

// UseCases is what the handler needs from the service layer — declared here, by its consumer.
type UseCases interface {
	Get(ctx context.Context, userID string) ([]model.CartLine, error)
	AddItem(ctx context.Context, userID, skuID string, qty int32, expectedPrice int64) (model.Change, error)
	SetItemQty(ctx context.Context, userID, skuID string, qty int32, expectedPrice int64) (model.Change, error)
	RemoveItem(ctx context.Context, userID, skuID string) (model.Change, error)
	Merge(ctx context.Context, userID, guestCartID string, lines []model.Line) (model.Merge, error)
	AddWishlist(ctx context.Context, userID, productID string) error
	RemoveWishlist(ctx context.Context, userID, productID string) error
	Wishlist(ctx context.Context, userID string) ([]string, error)
}

// Server implements cart.v1.CartService.
type Server struct {
	uc  UseCases
	log *slog.Logger
}

var _ cartv1connect.CartServiceHandler = (*Server)(nil)

// NewServer returns the handler.
func NewServer(uc UseCases, logger *slog.Logger) *Server { return &Server{uc: uc, log: logger} }

// GetCart implements CartService.GetCart.
func (s *Server) GetCart(ctx context.Context, _ *connect.Request[cartv1.GetCartRequest]) (*connect.Response[cartv1.GetCartResponse], error) {
	user, err := caller(ctx)
	if err != nil {
		return nil, s.toConnect(ctx, err)
	}
	lines, err := s.uc.Get(ctx, user)
	if err != nil {
		return nil, s.toConnect(ctx, err)
	}
	return connect.NewResponse(&cartv1.GetCartResponse{Cart: cartMsg(lines)}), nil
}

// AddItem implements CartService.AddItem.
func (s *Server) AddItem(ctx context.Context, req *connect.Request[cartv1.AddItemRequest]) (*connect.Response[cartv1.AddItemResponse], error) {
	user, err := caller(ctx)
	if err != nil {
		return nil, s.toConnect(ctx, err)
	}
	ch, err := s.uc.AddItem(ctx, user, req.Msg.GetSkuId(), req.Msg.GetQty(), req.Msg.GetExpectedUnitPriceVnd())
	if err != nil {
		return nil, s.toConnect(ctx, err)
	}
	return connect.NewResponse(&cartv1.AddItemResponse{Change: changeMsg(ch)}), nil
}

// SetItemQty implements CartService.SetItemQty.
func (s *Server) SetItemQty(ctx context.Context, req *connect.Request[cartv1.SetItemQtyRequest]) (*connect.Response[cartv1.SetItemQtyResponse], error) {
	user, err := caller(ctx)
	if err != nil {
		return nil, s.toConnect(ctx, err)
	}
	ch, err := s.uc.SetItemQty(ctx, user, req.Msg.GetSkuId(), req.Msg.GetQty(), req.Msg.GetExpectedUnitPriceVnd())
	if err != nil {
		return nil, s.toConnect(ctx, err)
	}
	return connect.NewResponse(&cartv1.SetItemQtyResponse{Change: changeMsg(ch)}), nil
}

// RemoveItem implements CartService.RemoveItem.
func (s *Server) RemoveItem(ctx context.Context, req *connect.Request[cartv1.RemoveItemRequest]) (*connect.Response[cartv1.RemoveItemResponse], error) {
	user, err := caller(ctx)
	if err != nil {
		return nil, s.toConnect(ctx, err)
	}
	ch, err := s.uc.RemoveItem(ctx, user, req.Msg.GetSkuId())
	if err != nil {
		return nil, s.toConnect(ctx, err)
	}
	return connect.NewResponse(&cartv1.RemoveItemResponse{Change: changeMsg(ch)}), nil
}

// MergeCart implements CartService.MergeCart.
func (s *Server) MergeCart(ctx context.Context, req *connect.Request[cartv1.MergeCartRequest]) (*connect.Response[cartv1.MergeCartResponse], error) {
	user, err := caller(ctx)
	if err != nil {
		return nil, s.toConnect(ctx, err)
	}
	in := make([]model.Line, len(req.Msg.GetLines()))
	for i, l := range req.Msg.GetLines() {
		in[i] = model.Line{SkuID: l.GetSkuId(), Qty: l.GetQty(), UnitPriceSeen: l.GetUnitPriceSeenVnd()}
	}
	m, err := s.uc.Merge(ctx, user, req.Msg.GetGuestCartId(), in)
	if err != nil {
		return nil, s.toConnect(ctx, err)
	}
	notes := make([]*cartv1.MergeNote, len(m.Notes))
	for i, n := range m.Notes {
		notes[i] = &cartv1.MergeNote{SkuId: n.SkuID, Outcome: mergeOutcomes[n.Outcome]}
	}
	return connect.NewResponse(&cartv1.MergeCartResponse{Cart: cartMsg(m.Lines), AlreadyMerged: m.AlreadyMerged, Notes: notes}), nil
}

// AddWishlist implements CartService.AddWishlist.
func (s *Server) AddWishlist(ctx context.Context, req *connect.Request[cartv1.AddWishlistRequest]) (*connect.Response[cartv1.AddWishlistResponse], error) {
	user, err := caller(ctx)
	if err == nil {
		err = s.uc.AddWishlist(ctx, user, req.Msg.GetProductId())
	}
	if err != nil {
		return nil, s.toConnect(ctx, err)
	}
	return connect.NewResponse(&cartv1.AddWishlistResponse{}), nil
}

// RemoveWishlist implements CartService.RemoveWishlist.
func (s *Server) RemoveWishlist(ctx context.Context, req *connect.Request[cartv1.RemoveWishlistRequest]) (*connect.Response[cartv1.RemoveWishlistResponse], error) {
	user, err := caller(ctx)
	if err == nil {
		err = s.uc.RemoveWishlist(ctx, user, req.Msg.GetProductId())
	}
	if err != nil {
		return nil, s.toConnect(ctx, err)
	}
	return connect.NewResponse(&cartv1.RemoveWishlistResponse{}), nil
}

// ListWishlist implements CartService.ListWishlist.
func (s *Server) ListWishlist(ctx context.Context, _ *connect.Request[cartv1.ListWishlistRequest]) (*connect.Response[cartv1.ListWishlistResponse], error) {
	user, err := caller(ctx)
	if err != nil {
		return nil, s.toConnect(ctx, err)
	}
	ids, err := s.uc.Wishlist(ctx, user)
	if err != nil {
		return nil, s.toConnect(ctx, err)
	}
	return connect.NewResponse(&cartv1.ListWishlistResponse{ProductIds: ids}), nil
}

var mergeOutcomes = map[model.MergeOutcome]cartv1.MergeOutcome{
	model.MergeUnavailable:  cartv1.MergeOutcome_MERGE_OUTCOME_UNAVAILABLE,
	model.MergeOutOfStock:   cartv1.MergeOutcome_MERGE_OUTCOME_OUT_OF_STOCK,
	model.MergeLimitReached: cartv1.MergeOutcome_MERGE_OUTCOME_LIMIT_REACHED,
	model.MergeCapped:       cartv1.MergeOutcome_MERGE_OUTCOME_CAPPED,
	model.MergePriceChanged: cartv1.MergeOutcome_MERGE_OUTCOME_PRICE_CHANGED,
}

func cartMsg(lines []model.CartLine) *cartv1.Cart {
	out := make([]*cartv1.CartLine, len(lines))
	for i, l := range lines {
		out[i] = &cartv1.CartLine{SkuId: l.SkuID, Qty: l.Qty, UnitPriceSeenVnd: l.UnitPriceSeen,
			UnitPriceVnd: l.Price, AvailableQty: l.Available, Buyable: l.Buyable, ProductId: l.ProductID}
	}
	return &cartv1.Cart{Lines: out}
}

var refusals = map[model.Refusal]cartv1.Refusal{
	model.RefusalNone:           cartv1.Refusal_REFUSAL_UNSPECIFIED,
	model.RefusalSkuUnavailable: cartv1.Refusal_REFUSAL_SKU_UNAVAILABLE,
	model.RefusalPriceChanged:   cartv1.Refusal_REFUSAL_PRICE_CHANGED,
	model.RefusalLimitReached:   cartv1.Refusal_REFUSAL_LIMIT_REACHED,
	model.RefusalOutOfStock:     cartv1.Refusal_REFUSAL_OUT_OF_STOCK,
}

func changeMsg(c model.Change) *cartv1.CartChange {
	return &cartv1.CartChange{Cart: cartMsg(c.Lines), Refusal: refusals[c.Refusal], AvailableQty: c.Available, CurrentPriceVnd: c.Price}
}

// toConnect maps a service error to a connect error. Only what the shopper or the gateway can act on is
// named; anything else is logged here and answered as INTERNAL.
func (s *Server) toConnect(ctx context.Context, err error) error {
	switch {
	case errors.Is(err, model.ErrUnauthenticated):
		return connect.NewError(connect.CodeUnauthenticated, errors.New("unauthenticated"))
	case errors.Is(err, model.ErrInvalidArgument):
		return connect.NewError(connect.CodeInvalidArgument, err)
	case errors.Is(err, model.ErrNotFound):
		return connect.NewError(connect.CodeNotFound, errors.New("not found"))
	case errors.Is(err, model.ErrLimitReached):
		return connect.NewError(connect.CodeFailedPrecondition, errors.New("limit reached"))
	case errors.Is(err, context.Canceled): // the caller gave up: not a server failure
		return connect.NewError(connect.CodeCanceled, errors.New("request canceled"))
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, model.ErrUnavailable), postgres.Unreachable(err):
		s.log.WarnContext(ctx, "cart rpc: unavailable", "error", err)
		return connect.NewError(connect.CodeUnavailable, errors.New("unavailable"))
	default:
		s.log.ErrorContext(ctx, "cart rpc failed", "error", err)
		return connect.NewError(connect.CodeInternal, errors.New("internal error"))
	}
}
