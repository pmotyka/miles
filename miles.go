package main

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"flag"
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

func main() {
	log.Info("Starting the main function")
	// Capture the command line argument --force-refresh
	forceRefresh := flag.Bool("force-refresh", false, "Force refresh the data from Peloton and Strava.")
	flag.Parse()

	// Load environment variables
	if err := godotenv.Load(); err != nil {
		log.Fatal("Error loading .env file")
	}

	pelotonOutputFile := os.Getenv("PELOTON_OUTPUT_FILE")
	if *forceRefresh || isFileOlderThan24Hours(pelotonOutputFile) {
		log.Infof("The file %s older than 24 hours or force refresh is enabled, refreshing data from Peloton.", pelotonOutputFile)
		callPelotonAPI(pelotonOutputFile)
	} else {
		log.Infof("The file %s is not older than 24 hours and force refresh is not enabled, not refreshing data from Peloton.", pelotonOutputFile)
	}

	pelotonMiles, err := summarizePelotonDistance(pelotonOutputFile)
	if err != nil {
		log.Error("Error summarizing Peloton distance:", err)
		return
	}

	stravaMiles, err := callStravaAPI()
	if err != nil {
		log.Error("Error calling Strava API:", err)
		return
	}

	generateTidbytJson(pelotonMiles, stravaMiles)
	googleStorageBucket := os.Getenv("GOOGLE_STORAGE_BUCKET")
	tidbytOutputFile := os.Getenv("TIDBYT_OUTPUT_FILE")
	if err := uploadFileToGCS(tidbytOutputFile, googleStorageBucket); err != nil {
		log.Error("Error uploading file to GCS:", err)
	}
}

// callPelotonAPI calls the Peloton API to get activities data and saves it as a CSV file
func callPelotonAPI(pelotonOutputFile string) {
	log.Info("Calling the Peloton API.")

	pelotonAPIBase := os.Getenv("PELOTON_API_BASE")
	pelotonUserID := os.Getenv("PELOTON_USER_ID")
	pelotonSessionID := os.Getenv("PELOTON_SESSION_ID")
	pelotonTimezone := os.Getenv("PELOTON_TIMEZONE")
	pelotonPlatform := os.Getenv("PELOTON_PLATFORM")
	pelotonAPIPath := os.Getenv("PELOTON_API_PATH")

	url := pelotonAPIBase + pelotonUserID + pelotonAPIPath + pelotonTimezone

	// Create a new request
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		log.Error("Error creating the request:", err)
		return
	}

	// Add the headers
	req.Header.Add("platform", pelotonPlatform)
	req.Header.Add("cookie", "peloton_session_id="+pelotonSessionID)

	// Make the request
	client := &http.Client{}
	resp, err := client.Do(req)
	if err != nil {
		log.Error("Error calling the Peloton API:", err)
		return
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		log.Error("Error reading the response body:", err)
		return
	}

	// Write the response body to a file
	if err := os.WriteFile(pelotonOutputFile, body, 0644); err != nil {
		log.Error("Error writing to file:", err)
		return
	}

	log.Infof("Activities data saved to %s.", pelotonOutputFile)
}

// callStravaAPI calls the Strava List Athlete Activities API and returns the total distance
func callStravaAPI() (float64, error) {
	log.Info("Calling the Strava API.")

	stravaAPIBase := os.Getenv("STRAVA_API_BASE")
	stravaAPIPath := os.Getenv("STRAVA_API_PATH")
	stravaClientID := os.Getenv("STRAVA_CLIENT_ID")
	stravaClientSecret := os.Getenv("STRAVA_CLIENT_SECRET")
	stravaRefreshToken := os.Getenv("STRAVA_REFRESH_TOKEN")
	stravaOAuthBase := os.Getenv("STRAVA_OAUTH_BASE")

	stravaURL := stravaAPIBase + stravaAPIPath

	// Get a new access token using the refresh token
	data := url.Values{}
	data.Set("client_id", stravaClientID)
	data.Set("client_secret", stravaClientSecret)
	data.Set("grant_type", "refresh_token")
	data.Set("refresh_token", stravaRefreshToken)

	req, err := http.NewRequest("POST", stravaOAuthBase, bytes.NewBufferString(data.Encode()))
	if err != nil {
		return 0, err
	}
	req.Header.Add("Content-Type", "application/x-www-form-urlencoded")

	client := &http.Client{}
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
func generateTidbytJson(pelotonMiles float64, stravaMiles float64) {
	googleStorageBucket := os.Getenv("GOOGLE_STORAGE_BUCKET")
	tidbytOutputFile := os.Getenv("TIDBYT_OUTPUT_FILE")
	totalMiles := pelotonMiles + stravaMiles
	data := map[string]interface{}{
		"feed_url":    "https://storage.googleapis.com/" + googleStorageBucket + "/miles.json",
		"title_image": "https://storage.googleapis.com/" + googleStorageBucket + "/bike.png",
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
		log.Error("Error marshalling JSON:", err)
		return
	}

	emitLogToGoogleCloud("Peloton total distance: "+strconv.FormatFloat(pelotonMiles, 'f', 2, 64)+" miles", "INFO")
	emitLogToGoogleCloud("Strava total distance: "+strconv.FormatFloat(stravaMiles, 'f', 2, 64)+" miles", "INFO")
	emitLogToGoogleCloud("Total distance: "+strconv.FormatFloat(totalMiles, 'f', 2, 64)+" miles", "INFO")

	log.Infof("Generated Tidbyt JSON: %s", resultJSON)

	if err := os.WriteFile(tidbytOutputFile, resultJSON, 0644); err != nil {
		log.Error("Error writing JSON to file:", err)
	}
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

	emitLogToGoogleCloud("File "+filename+" uploaded to bucket "+bucketName, "INFO")
	log.Infof("File %s uploaded to bucket %s.", filename, bucketName)
	return nil
}

// emitLogToGoogleCloud sends a log message to Google Cloud Logging
func emitLogToGoogleCloud(message string, severity string) error {
	ctx := context.Background()
	projectId := os.Getenv("GOOGLE_CLOUD_PROJECT_ID")
	//TODO: init the Google Cloud Logging client in the main function?
	client, err := logging.NewClient(ctx, projectId)
	if err != nil {
		log.Error("Failed to create Google Cloud Logging client:", err)
		return err
	}
	defer client.Close()

	logName := os.Getenv("GOOGLE_LOGGING_BUCKET")
	// Create a logger
	logger := client.Logger(logName)

	// Map severity string to logging severity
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

	hostname, err := os.Hostname()
	if err != nil {
		log.Error("Error getting hostname:", err)
		hostname = "unknown"
	}

	// Write the log entry
	logger.Log(logging.Entry{
		Payload:  message,
		Severity: logSeverity,
		Labels:   map[string]string{"source": "miles.go", "host": hostname},
	})

	// Flush the logs to ensure they are sent
	if err := client.Close(); err != nil {
		log.Printf("Failed to flush logs: %v", err)
		return err
	}

	log.Infof("Log message emitted to Google Cloud: %s", message)
	return nil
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
