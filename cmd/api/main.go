package main

import (
	"coffee-bud/internal/database"
	"coffee-bud/internal/server"
	"errors"
	"log"
	"net/http"
	"time"
)

func main() {
	/** DATABASE CONNECTION **/
	db := database.ConnectDatabase()
	defer func() {
		if err := db.Close(); err != nil {
			log.Fatalf("error closing database:\n%v", err.Error())
		}
	}()

	/** API **/
	srv := &http.Server{
		Addr:              ":8080",
		Handler:           server.NewRouter(db),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
	}
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Printf("error running server: %v", err)
	}
}
