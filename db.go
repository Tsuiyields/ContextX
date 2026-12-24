package main

import (
	"database/sql"
	"log"

	"github.com/Tsuiyields/contextx/backend/database"
)

var dbConn *sql.DB

// openDatabase opens the shared SQLite connection; the App keeps one handle
// for the whole process (modernc/sqlite serialises on it).
func openDatabase() (*sql.DB, error) {
	if dbConn != nil {
		return dbConn, nil
	}
	db, err := database.Open()
	if err != nil {
		return nil, err
	}
	dbConn = db
	return dbConn, nil
}

func dbPathForStatus() (string, error) {
	return database.DefaultPath()
}

func closeDatabase() {
	if dbConn != nil {
		if err := dbConn.Close(); err != nil {
			log.Printf("close db: %v", err)
		}
		dbConn = nil
	}
}
