package main

import (
	"coffee-bud/internal/database"
	"coffee-bud/internal/server"
	"fmt"
	"log"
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
	if err := server.NewRouter(db).Run(":8080"); err != nil {
		fmt.Printf("error running router: %v", err.Error())
		return
	}
}
