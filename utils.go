package main

import (
	"os"
	"time"

	"github.com/sirupsen/logrus"
)

// isFileOlderThan24Hours checks if the file is older than 24 hours
func isFileOlderThan24Hours(filename string) bool {
	info, err := os.Stat(filename)
	if err != nil {
		logrus.Error("Error stating the file:", err)
		return true
	}

	modTime := info.ModTime()
	return time.Since(modTime) > 24*time.Hour
}

// findColumnIndex finds the index of a column in the CSV headers
func findColumnIndex(headers []string, columnName string) int {
	for i, header := range headers {
		if header == columnName {
			return i
		}
	}
	return -1
}
