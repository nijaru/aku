package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/nijaru/aku"
)

func StreamReader(ctx context.Context, _ struct{}) (aku.Stream, error) {
	reader := strings.NewReader("This is a streamed response from an io.Reader")
	return aku.Stream{
		Reader:      reader,
		ContentType: "text/plain",
	}, nil
}

func StreamSSE(ctx context.Context, _ struct{}) (*aku.SSE, error) {
	return &aku.SSE{Send: func(ctx context.Context, emit func(aku.Event) error) error {
		timer := time.NewTicker(time.Second)
		defer timer.Stop()
		for i := range 5 {
			select {
			case <-ctx.Done():
				return nil
			case now := <-timer.C:
				if err := emit(aku.Event{ID: fmt.Sprint(i), Data: fmt.Sprintf("Event number %d at %s", i, now.Format(time.TimeOnly))}); err != nil {
					return err
				}
			}
		}
		return nil
	}}, nil
}

func main() {
	app, err := aku.Build(
		aku.Config{},
		aku.Get("/stream", StreamReader),
		aku.Get("/events", StreamSSE),
	)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println("Server running on http://localhost:8080")
	fmt.Println("Try: curl -N http://localhost:8080/events")
	srv := &http.Server{
		Addr:              ":8080",
		Handler:           app,
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	log.Fatal(srv.ListenAndServe())
}
