package main

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"strconv"
	"time"

	"github.com/sirupsen/logrus"
)

// PelotonClient handles Peloton API operations
type PelotonClient struct {
	config *Config
	client *http.Client
}

// NewPelotonClient creates a new Peloton client
func NewPelotonClient(config *Config) *PelotonClient {
	return &PelotonClient{
		config: config,
		client: &http.Client{Timeout: 30 * time.Second},
	}
}

// FetchActivities calls the Peloton API to get activities data and saves it as a CSV file
func (p *PelotonClient) FetchActivities() error {
	logrus.Info("Calling the Peloton API")

	url := p.config.PelotonAPIBase + p.config.PelotonUserID + p.config.PelotonAPIPath + p.config.PelotonTimezone

	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return fmt.Errorf("error creating request: %w", err)
	}

	req.Header.Add("platform", p.config.PelotonPlatform)
	req.Header.Add("cookie", "peloton_session_id="+p.config.PelotonSessionID)

	resp, err := p.client.Do(req)
	if err != nil {
		return fmt.Errorf("error calling Peloton API: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("error reading response body: %w", err)
	}

	if err := os.WriteFile(p.config.PelotonOutputFile, body, 0644); err != nil {
		return fmt.Errorf("error writing to file: %w", err)
	}

	logrus.Infof("Activities data saved to %s", p.config.PelotonOutputFile)
	return nil
}

// SummarizeDistance reads the CSV file and summarizes the Distance column for current year
func (p *PelotonClient) SummarizeDistance() (float64, error) {
	file, err := os.Open(p.config.PelotonOutputFile)
	if err != nil {
		return 0, fmt.Errorf("error opening file: %w", err)
	}
	defer file.Close()

	reader := csv.NewReader(file)
	headers, err := reader.Read()
	if err != nil {
		return 0, fmt.Errorf("error reading CSV headers: %w", err)
	}

	timestampIndex := findColumnIndex(headers, "Workout Timestamp")
	if timestampIndex == -1 {
		return 0, errors.New("workout timestamp column not found")
	}

	distanceIndex := findColumnIndex(headers, "Distance (mi)")
	if distanceIndex == -1 {
		return 0, errors.New("distance (mi) column not found")
	}

	var totalDistance float64
	currentYear := strconv.Itoa(time.Now().Year())

	for {
		record, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return 0, fmt.Errorf("error reading CSV record: %w", err)
		}

		if len(record[timestampIndex]) >= 4 && record[timestampIndex][:4] == currentYear {
			if record[distanceIndex] != "" {
				distance, err := strconv.ParseFloat(record[distanceIndex], 64)
				if err != nil {
					logrus.Warn("Error parsing distance:", err)
					continue
				}
				totalDistance += distance
			}
		}
	}

	return math.Round(totalDistance*100) / 100, nil
}
