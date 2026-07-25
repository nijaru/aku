package aku_test

import (
	"context"
	"net/http"

	"github.com/nijaru/aku"
)

type contractRequest struct {
	Cookie struct {
		Session string `cookie:"session"`
	}
}

type contractResponse struct {
	Status      int         `status:""`
	Location    string      `header:"Location"`
	SetCookie   http.Cookie `cookie:""`
	ContentType string      `header:"Content-Type"`
	Body        aku.HTML    `body:""`
}

func contractHandler(context.Context, contractRequest) (contractResponse, error) {
	return contractResponse{
		Status:   http.StatusCreated,
		Location: "/items/1",
		SetCookie: http.Cookie{
			Name:  "session",
			Value: "new",
		},
		Body: "<h1>created</h1>",
	}, nil
}

var _ aku.Handler[contractRequest, contractResponse] = contractHandler
