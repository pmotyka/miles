package main

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"strconv"

	"github.com/sirupsen/logrus"
)

// TidbytGenerator handles Tidbyt JSON generation
type TidbytGenerator struct {
	config *Config
}

// NewTidbytGenerator creates a new Tidbyt generator
func NewTidbytGenerator(config *Config) *TidbytGenerator {
	return &TidbytGenerator{config: config}
}

// GenerateJSON creates the Tidbyt JSON structure and saves it to file
func (t *TidbytGenerator) GenerateJSON(cloudLogger *CloudLogger, pelotonMiles float64, stravaMiles float64) error {
	totalMiles := pelotonMiles + stravaMiles

	data := map[string]interface{}{
		"feed_url":    "https://storage.googleapis.com/" + t.config.GoogleStorageBucket + "/miles.json",
		"title_image": "https://storage.googleapis.com/" + t.config.GoogleStorageBucket + "/bike.png",
		"title_text":  "Bike Miles",
		"data": []map[string]string{
			{
				"title": "Peloton",
				"value": strconv.Itoa(int(math.Round(pelotonMiles))) + "-" + strconv.Itoa(int(math.Round((pelotonMiles/totalMiles)*100))) + "%",
				"color": "FF0000",
			},
			{
				"title": "Strava",
				"value": strconv.Itoa(int(math.Round(stravaMiles))) + "-" + strconv.Itoa(int(math.Round((stravaMiles/totalMiles)*100))) + "%",
				"color": "FFA500",
			},
			{
				"title": "Total",
				"value": strconv.Itoa(int(math.Round(totalMiles))),
				"color": "66FF00",
			},
		},
	}

	resultJSON, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		return fmt.Errorf("error marshalling JSON: %w", err)
	}

	// Log to cloud if available
	if cloudLogger != nil {
		cloudLogger.Log("Peloton total distance: "+strconv.FormatFloat(pelotonMiles, 'f', 2, 64)+" miles", "INFO")
		cloudLogger.Log("Strava total distance: "+strconv.FormatFloat(stravaMiles, 'f', 2, 64)+" miles", "INFO")
		cloudLogger.Log("Total distance: "+strconv.FormatFloat(totalMiles, 'f', 2, 64)+" miles", "INFO")
	}

	logrus.Infof("Generated Tidbyt JSON: %s", resultJSON)

	if err := os.WriteFile(t.config.TidbytOutputFile, resultJSON, 0644); err != nil {
		return fmt.Errorf("error writing JSON to file: %w", err)
	}

	return nil
}
