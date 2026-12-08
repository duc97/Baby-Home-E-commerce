package handler

import (
	"context"

	"github.com/duc97/Baby-Home-E-commerce/backend/libs/go-common/authn"
	"github.com/duc97/Baby-Home-E-commerce/backend/services/cart/internal/model"
)

func caller(ctx context.Context) (string, error) {
	if c, ok := authn.CallerFrom(ctx); ok {
		return c.ID, nil
	}
	return "", model.ErrUnauthenticated
}
