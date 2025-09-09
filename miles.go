package main

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"time"

	"cloud.google.com/go/logging"
	"cloud.google.com/go/storage"
	"github.com/joho/godotenv"
	"github.com/oliveagle/jsonpath"
	"github.com/sirupsen/logrus"
)

// Initialize the logger
var log = logrus.New()

// Config holds all configuration values
type Config struct {
	// Peloton settings
	PelotonAPIBase    string
	PelotonUserID     string
	PelotonSessionID  string
	PelotonTimezone   string
	PelotonPlatform   string
	PelotonAPIPath    string
	PelotonOutputFile string

	// Strava settings
	StravaAPIBase      string
	StravaAPIPath      string
	StravaClientID     string
	StravaClientSecret string
	StravaRefreshToken string
	StravaOAuthBase    string

	// Google Cloud settings
	GoogleCredentials    string
	GoogleStorageBucket  string
	GoogleLoggingBucket  string
	GoogleCloudProjectID string

	// Output settings
	TidbytOutputFile string
}

// LoadConfig loads configuration from environment variables
func LoadConfig() (*Config, error) {
	if err := godotenv.Load(); err != nil {
		log.Warn("No .env file found, using environment variables")
	}

	config := &Config{
		PelotonAPIBase:       os.Getenv("PELOTON_API_BASE"),
		PelotonUserID:        os.Getenv("PELOTON_USER_ID"),
		PelotonSessionID:     os.Getenv("PELOTON_SESSION_ID"),
		PelotonTimezone:      os.Getenv("PELOTON_TIMEZONE"),
		PelotonPlatform:      os.Getenv("PELOTON_PLATFORM"),
		PelotonAPIPath:       os.Getenv("PELOTON_API_PATH"),
		PelotonOutputFile:    os.Getenv("PELOTON_OUTPUT_FILE"),
		StravaAPIBase:        os.Getenv("STRAVA_API_BASE"),
		StravaAPIPath:        os.Getenv("STRAVA_API_PATH"),
		StravaClientID:       os.Getenv("STRAVA_CLIENT_ID"),
		StravaClientSecret:   os.Getenv("STRAVA_CLIENT_SECRET"),
		StravaRefreshToken:   os.Getenv("STRAVA_REFRESH_TOKEN"),
		StravaOAuthBase:      os.Getenv("STRAVA_OAUTH_BASE"),
		GoogleCredentials:    os.Getenv("GOOGLE_APPLICATION_CREDENTIALS"),
		GoogleStorageBucket:  os.Getenv("GOOGLE_STORAGE_BUCKET"),
		GoogleLoggingBucket:  os.Getenv("GOOGLE_LOGGING_BUCKET"),
		GoogleCloudProjectID: os.Getenv("GOOGLE_CLOUD_PROJECT_ID"),
		TidbytOutputFile:     os.Getenv("TIDBYT_OUTPUT_FILE"),
	}

	// Validate required fields
	if config.PelotonOutputFile == "" {
		config.PelotonOutputFile = "activities.csv"
	}
	if config.TidbytOutputFile == "" {
		config.TidbytOutputFile = "miles.json"
	}

	return config, nil
}

func main() {
	log.Info("Starting miles aggregator")

	forceRefresh := flag.Bool("force-refresh", false, "Force refresh the data from Peloton and Strava.")
	flag.Parse()

	config, err := LoadConfig()
	if err != nil {
		log.Fatal("Error loading configuration:", err)
	}

	ctx := context.Background()
	cloudLogger, err := NewCloudLogger(ctx)
	if err != nil {
		log.Warn("Failed to initialize cloud logging:", err)
		cloudLogger = nil
	} else {
		defer cloudLogger.Close()
	}

	if err := run(ctx, config, cloudLogger, *forceRefresh); err != nil {
		log.Fatal("Application error:", err)
	}
}

func run(ctx context.Context, config *Config, cloudLogger *CloudLogger, forceRefresh bool) error {
	// Check if we need to refresh Peloton data
	if forceRefresh || isFileOlderThan24Hours(config.PelotonOutputFile) {
		log.Infof("Refreshing Peloton data (file: %s)", config.PelotonOutputFile)
		if err := callPelotonAPI(config); err != nil {
			return fmt.Errorf("failed to call Peloton API: %w", err)
		}
	} else {
		log.Infof("Using cached Peloton data (file: %s)", config.PelotonOutputFile)
	}

	pelotonMiles, err := summarizePelotonDistance(config.PelotonOutputFile)
	if err != nil {
		return fmt.Errorf("failed to summarize Peloton distance: %w", err)
	}

	stravaMiles, err := callStravaAPI(config)
	if err != nil {
		return fmt.Errorf("failed to call Strava API: %w", err)
	}

	if err := generateTidbytJson(config, cloudLogger, pelotonMiles, stravaMiles); err != nil {
		return fmt.Errorf("failed to generate Tidbyt JSON: %w", err)
	}

	if err := uploadFileToGCS(config.TidbytOutputFile, config.GoogleStorageBucket); err != nil {
		return fmt.Errorf("failed to upload file to GCS: %w", err)
	}

	log.Info("Miles aggregation completed successfully")
	return nil
}

// callPelotonAPI calls the Peloton API to get activities data and saves it as a CSV file
func callPelotonAPI(config *Config) error {
	log.Info("Calling the Peloton API.")

	url := config.PelotonAPIBase + config.PelotonUserID + config.PelotonAPIPath + config.PelotonTimezone

	// Create a new request
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return fmt.Errorf("error creating request: %w", err)
	}

	// Add the headers
	req.Header.Add("platform", config.PelotonPlatform)
	req.Header.Add("cookie", "peloton_session_id="+config.PelotonSessionID)

	// Make the request with timeout
	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("error calling Peloton API: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("error reading response body: %w", err)
	}

	// Write the response body to a file
	if err := os.WriteFile(config.PelotonOutputFile, body, 0644); err != nil {
		return fmt.Errorf("error writing to file: %w", err)
	}

	log.Infof("Activities data saved to %s.", config.PelotonOutputFile)
	return nil
}

// callStravaAPI calls the Strava List Athlete Activities API and returns the total distance
func callStravaAPI(config *Config) (float64, error) {
	log.Info("Calling the Strava API.")

	stravaURL := config.StravaAPIBase + config.StravaAPIPath

	// Get a new access token using the refresh token
	data := url.Values{}
	data.Set("client_id", config.StravaClientID)
	data.Set("client_secret", config.StravaClientSecret)
	data.Set("grant_type", "refresh_token")
	data.Set("refresh_token", config.StravaRefreshToken)

	req, err := http.NewRequest("POST", config.StravaOAuthBase, bytes.NewBufferString(data.Encode()))
	if err != nil {
		return 0, err
	}
	req.Header.Add("Content-Type", "application/x-www-form-urlencoded")

	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()

	var res map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&res); err != nil {
		return 0, err
	}
	accessToken, ok := res["access_token"].(string)
	if !ok || accessToken == "" {
		log.Error("Access token is missing or invalid.")
		return 0, errors.New("access token is missing or invalid")
	}

	// Create a new request
	req, err = http.NewRequest("GET", stravaURL, nil)
	if err != nil {
		log.Error("Error creating the request:", err)
		return 0, err
	}

	// Add the authorization header
	req.Header.Add("Authorization", "Bearer "+accessToken)

	// Make the request
	resp, err = client.Do(req)
	if err != nil {
		log.Error("Error calling the Strava API:", err)
		return 0, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		log.Error("Error reading the response body:", err)
		return 0, err
	}

	// Parse the JSON response
	var responseData map[string]interface{}
	if err := json.Unmarshal(body, &responseData); err != nil {
		log.Error("Error unmarshalling JSON:", err)
		return 0, err
	}

	// Pretty print the full JSON response to stdout
	prettyJSON, err := json.MarshalIndent(responseData, "", "  ")
	if err != nil {
		log.Error("Error pretty printing JSON:", err)
	} else {
		log.Infof("Full Strava API JSON response:\n%s", prettyJSON)
	}

	// Extract the total distance using jsonpath
	totalDistancePath := "$.ytd_ride_totals.distance"
	totalDistance, err := jsonpath.JsonPathLookup(responseData, totalDistancePath)
	if err != nil {
		log.Error("Error extracting total distance using jsonpath:", err)
		return 0, err
	}

	// Convert total distance from meters to miles
	totalDistanceMiles := totalDistance.(float64) * 0.000621371
	return totalDistanceMiles, nil
}

// summarizePelotonDistance reads the CSV file and summarizes the Distance column
func summarizePelotonDistance(pelotonOutputFile string) (float64, error) {
	file, err := os.Open(pelotonOutputFile)
	if err != nil {
		log.Error("Error opening the file:", err)
		return 0, err
	}
	defer file.Close()

	reader := csv.NewReader(file)
	headers, err := reader.Read()
	if err != nil {
		log.Error("Error reading the CSV file:", err)
		return 0, err
	}

	timestampIndex := findColumnIndex(headers, "Workout Timestamp")
	if timestampIndex == -1 {
		log.Error("Workout Timestamp column not found")
		return 0, errors.New("workout timestamp column not found")
	}

	distanceIndex := findColumnIndex(headers, "Distance (mi)")
	if distanceIndex == -1 {
		log.Error("Distance (mi) column not found")
		return 0, errors.New("distance (mi) column not found")
	}

	var totalDistance float64
	var count int
	currentYear := strconv.Itoa(time.Now().Year())

	for {
		record, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			log.Error("Error reading the CSV file:", err)
			return 0, err
		}

		if len(record[timestampIndex]) >= 4 && record[timestampIndex][:4] == currentYear {
			if record[distanceIndex] != "" {
				distance, err := strconv.ParseFloat(record[distanceIndex], 64)
				if err != nil {
					log.Error("Error parsing distance:", err)
					continue
				}
				totalDistance += distance
				count++
			}
		}
	}

	result := map[string]float64{}
	result["pelotonMiles"] = math.Round(totalDistance*100) / 100
	return result["pelotonMiles"], nil
}

// generateTidbytJson creates the specified JSON structure
func generateTidbytJson(config *Config, cloudLogger *CloudLogger, pelotonMiles float64, stravaMiles float64) error {
	totalMiles := pelotonMiles + stravaMiles
	data := map[string]interface{}{
		"feed_url":    "https://storage.googleapis.com/" + config.GoogleStorageBucket + "/miles.json",
		"title_image": "https://storage.googleapis.com/" + config.GoogleStorageBucket + "/bike.png",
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

	log.Infof("Generated Tidbyt JSON: %s", resultJSON)

	if err := os.WriteFile(config.TidbytOutputFile, resultJSON, 0644); err != nil {
		return fmt.Errorf("error writing JSON to file: %w", err)
	}

	return nil
}

// uploadFileToGCS uploads a file to Google Cloud Storage
func uploadFileToGCS(filename string, bucketName string) error {
	// Set up Google Cloud Storage authentication
	credentialsFile := os.Getenv("GOOGLE_APPLICATION_CREDENTIALS")
	if credentialsFile == "" {
		log.Error("GOOGLE_APPLICATION_CREDENTIALS environment variable is not set.")
		return errors.New("missing Google Cloud credentials")
	}
	ctx := context.Background()
	client, err := storage.NewClient(ctx)
	if err != nil {
		log.Error("Failed to create client:", err)
		return err
	}
	defer client.Close()

	f, err := os.Open(filename)
	if err != nil {
		log.Error("Failed to open file:", err)
		return err
	}
	defer f.Close()

	wc := client.Bucket(bucketName).Object(filename).NewWriter(ctx)
	if _, err = io.Copy(wc, f); err != nil {
		log.Error("Failed to copy file to bucket:", err)
		return err
	}
	if err := wc.Close(); err != nil {
		log.Error("Failed to close writer:", err)
		return err
	}

	log.Infof("File %s uploaded to bucket %s.", filename, bucketName)
	return nil
}

// CloudLogger wraps Google Cloud Logging client for reuse
type CloudLogger struct {
	client   *logging.Client
	logger   *logging.Logger
	hostname string
}

// NewCloudLogger creates a new CloudLogger instance
func NewCloudLogger(ctx context.Context) (*CloudLogger, error) {
	projectId := os.Getenv("GOOGLE_CLOUD_PROJECT_ID")
	if projectId == "" {
		return nil, errors.New("GOOGLE_CLOUD_PROJECT_ID not set")
	}

	client, err := logging.NewClient(ctx, projectId)
	if err != nil {
		return nil, err
	}

	logName := os.Getenv("GOOGLE_LOGGING_BUCKET")
	if logName == "" {
		logName = "miles" // default log name
	}

	hostname, err := os.Hostname()
	if err != nil {
		hostname = "unknown"
	}

	return &CloudLogger{
		client:   client,
		logger:   client.Logger(logName),
		hostname: hostname,
	}, nil
}

// Close closes the CloudLogger client
func (cl *CloudLogger) Close() error {
	return cl.client.Close()
}

// Log sends a log message to Google Cloud Logging
func (cl *CloudLogger) Log(message string, severity string) {
	var logSeverity logging.Severity
	switch severity {
	case "DEBUG":
		logSeverity = logging.Debug
	case "INFO":
		logSeverity = logging.Info
	case "WARNING":
		logSeverity = logging.Warning
	case "ERROR":
		logSeverity = logging.Error
	case "CRITICAL":
		logSeverity = logging.Critical
	default:
		logSeverity = logging.Default
	}

	cl.logger.Log(logging.Entry{
		Payload:  message,
		Severity: logSeverity,
		Labels:   map[string]string{"source": "miles.go", "host": cl.hostname},
	})
}

// isFileOlderThan24Hours checks if the file is older than 24 hours
func isFileOlderThan24Hours(filename string) bool {
	info, err := os.Stat(filename)
	if err != nil {
		log.Error("Error stating the file:", err)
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
