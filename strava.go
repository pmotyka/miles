package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	"github.com/oliveagle/jsonpath"
	"github.com/sirupsen/logrus"
)

// StravaClient handles Strava API operations
type StravaClient struct {
	config *Config
	client *http.Client
}

// NewStravaClient creates a new Strava client
func NewStravaClient(config *Config) *StravaClient {
	return &StravaClient{
		config: config,
		client: &http.Client{Timeout: 30 * time.Second},
	}
}

// GetYearToDateMiles calls the Strava API and returns the total distance in miles
func (s *StravaClient) GetYearToDateMiles() (float64, error) {
	logrus.Info("Calling the Strava API")

	accessToken, err := s.refreshAccessToken()
	if err != nil {
		return 0, fmt.Errorf("failed to refresh access token: %w", err)
	}

	stravaURL := s.config.StravaAPIBase + s.config.StravaAPIPath

	req, err := http.NewRequest("GET", stravaURL, nil)
	if err != nil {
		return 0, fmt.Errorf("error creating request: %w", err)
	}

	req.Header.Add("Authorization", "Bearer "+accessToken)

	resp, err := s.client.Do(req)
	if err != nil {
		return 0, fmt.Errorf("error calling Strava API: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return 0, fmt.Errorf("error reading response body: %w", err)
	}

	var responseData map[string]interface{}
	if err := json.Unmarshal(body, &responseData); err != nil {
		return 0, fmt.Errorf("error unmarshalling JSON: %w", err)
	}

	// Log the response for debugging
	prettyJSON, err := json.MarshalIndent(responseData, "", "  ")
	if err != nil {
		logrus.Error("Error pretty printing JSON:", err)
	} else {
		logrus.Infof("Strava API response:\n%s", prettyJSON)
	}

	// Extract the total distance using jsonpath
	totalDistancePath := "$.ytd_ride_totals.distance"
	totalDistance, err := jsonpath.JsonPathLookup(responseData, totalDistancePath)
	if err != nil {
		return 0, fmt.Errorf("error extracting total distance: %w", err)
	}

	// Convert total distance from meters to miles
	totalDistanceMiles := totalDistance.(float64) * 0.000621371
	return totalDistanceMiles, nil
}

// refreshAccessToken gets a new access token using the refresh token
func (s *StravaClient) refreshAccessToken() (string, error) {
	data := url.Values{}
	data.Set("client_id", s.config.StravaClientID)
	data.Set("client_secret", s.config.StravaClientSecret)
	data.Set("grant_type", "refresh_token")
	data.Set("refresh_token", s.config.StravaRefreshToken)

	req, err := http.NewRequest("POST", s.config.StravaOAuthBase, bytes.NewBufferString(data.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Add("Content-Type", "application/x-www-form-urlencoded")

	resp, err := s.client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	var res map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&res); err != nil {
		return "", err
	}

	accessToken, ok := res["access_token"].(string)
	if !ok || accessToken == "" {
		return "", errors.New("access token is missing or invalid")
	}

	return accessToken, nil
}
