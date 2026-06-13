package main

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"cloud.google.com/go/logging"
	"cloud.google.com/go/storage"
	"github.com/joho/godotenv"
	"github.com/oliveagle/jsonpath"
	"github.com/sirupsen/logrus"
)

// Initialize the logger
var log = logrus.New()

type MileagePoint struct {
	DayOfYear  int
	Cumulative float64
}

type MileageActivity struct {
	Date          time.Time
	DistanceMiles float64
}

type SourceProgress struct {
	Name   string
	Points []MileagePoint
	Total  float64
}

type StrokePattern struct {
	Dash int
	Gap  int
}

type WebProgressResponse struct {
	Year               int               `json:"year"`
	Goal               float64           `json:"goal"`
	PredictionStartDay int               `json:"predictionStartDay"`
	Days               []WebProgressDay  `json:"days"`
	Totals             WebProgressTotals `json:"totals"`
	ProjectedTotals    WebProgressTotals `json:"projectedTotals"`
}

type WebProgressDay struct {
	Date             string  `json:"date"`
	DayOfYear        int     `json:"dayOfYear"`
	Peloton          float64 `json:"peloton"`
	Strava           float64 `json:"strava"`
	Total            float64 `json:"total"`
	Goal             float64 `json:"goal"`
	ProjectedPeloton float64 `json:"projectedPeloton"`
	ProjectedStrava  float64 `json:"projectedStrava"`
	ProjectedTotal   float64 `json:"projectedTotal"`
}

type WebProgressTotals struct {
	Peloton float64 `json:"peloton"`
	Strava  float64 `json:"strava"`
	Total   float64 `json:"total"`
}

type StravaActivitiesCache struct {
	FetchedAt  time.Time              `json:"fetched_at"`
	Year       int                    `json:"year"`
	Activities []StravaCachedActivity `json:"activities"`
}

type StravaCachedActivity struct {
	StartDate     string  `json:"start_date"`
	DistanceMiles float64 `json:"distance_miles"`
	Type          string  `json:"type,omitempty"`
	SportType     string  `json:"sport_type,omitempty"`
}

type StravaAPIActivity struct {
	StartDate string  `json:"start_date"`
	Distance  float64 `json:"distance"`
	Type      string  `json:"type"`
	SportType string  `json:"sport_type"`
}

const defaultAnnualMileageGoal = 5000.0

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
	StravaAPIBase              string
	StravaAPIPath              string
	StravaClientID             string
	StravaClientSecret         string
	StravaRefreshToken         string
	StravaOAuthBase            string
	StravaActivitiesAPIPath    string
	StravaActivitiesOutputFile string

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
		PelotonAPIBase:             os.Getenv("PELOTON_API_BASE"),
		PelotonUserID:              os.Getenv("PELOTON_USER_ID"),
		PelotonSessionID:           os.Getenv("PELOTON_SESSION_ID"),
		PelotonTimezone:            os.Getenv("PELOTON_TIMEZONE"),
		PelotonPlatform:            os.Getenv("PELOTON_PLATFORM"),
		PelotonAPIPath:             os.Getenv("PELOTON_API_PATH"),
		PelotonOutputFile:          os.Getenv("PELOTON_OUTPUT_FILE"),
		StravaAPIBase:              os.Getenv("STRAVA_API_BASE"),
		StravaAPIPath:              os.Getenv("STRAVA_API_PATH"),
		StravaClientID:             os.Getenv("STRAVA_CLIENT_ID"),
		StravaClientSecret:         os.Getenv("STRAVA_CLIENT_SECRET"),
		StravaRefreshToken:         os.Getenv("STRAVA_REFRESH_TOKEN"),
		StravaOAuthBase:            os.Getenv("STRAVA_OAUTH_BASE"),
		StravaActivitiesAPIPath:    os.Getenv("STRAVA_ACTIVITIES_API_PATH"),
		StravaActivitiesOutputFile: os.Getenv("STRAVA_ACTIVITIES_OUTPUT_FILE"),
		GoogleCredentials:          os.Getenv("GOOGLE_APPLICATION_CREDENTIALS"),
		GoogleStorageBucket:        os.Getenv("GOOGLE_STORAGE_BUCKET"),
		GoogleLoggingBucket:        os.Getenv("GOOGLE_LOGGING_BUCKET"),
		GoogleCloudProjectID:       os.Getenv("GOOGLE_CLOUD_PROJECT_ID"),
		TidbytOutputFile:           os.Getenv("TIDBYT_OUTPUT_FILE"),
	}

	// Validate required fields
	if config.PelotonOutputFile == "" {
		config.PelotonOutputFile = "activities.csv"
	}
	if config.TidbytOutputFile == "" {
		config.TidbytOutputFile = "miles.json"
	}
	if config.StravaActivitiesAPIPath == "" {
		config.StravaActivitiesAPIPath = "/athlete/activities"
	}
	if config.StravaActivitiesOutputFile == "" {
		config.StravaActivitiesOutputFile = "strava-activities.json"
	}

	return config, nil
}

func main() {
	log.Info("Starting miles aggregator")

	forceRefresh := flag.Bool("force-refresh", false, "Force refresh the data from Peloton and Strava.")
	graphOnly := flag.Bool("graph-only", false, "Generate a mileage progress PNG and exit.")
	graphOutput := flag.String("graph-output", "mileage-progress.png", "PNG file to write for mileage progress graph.")
	graphYear := flag.Int("graph-year", time.Now().Year(), "Year to graph.")
	annualGoal := flag.Float64("annual-goal", defaultAnnualMileageGoal, "Annual aggregate mileage goal.")
	serve := flag.Bool("serve", false, "Run the local mileage progress web application.")
	addr := flag.String("addr", "127.0.0.1:8080", "Address for the local web application.")
	flag.Parse()

	config, err := LoadConfig()
	if err != nil {
		log.Fatal("Error loading configuration:", err)
	}

	if *graphOnly {
		if err := generateMileageProgressGraph(config, *graphOutput, *graphYear, *annualGoal, *forceRefresh); err != nil {
			log.Fatal("Failed to generate graph:", err)
		}
		log.Infof("Mileage progress graph written to %s", *graphOutput)
		return
	}

	if *serve {
		if err := serveWebApp(config, *addr, *graphYear, *annualGoal, *forceRefresh); err != nil {
			log.Fatal("Failed to serve web app:", err)
		}
		return
	}

	ctx := context.Background()
	cloudLogger, err := NewCloudLogger(ctx)
	if err != nil {
		log.Warn("Failed to initialize cloud logging:", err)
		cloudLogger = nil
	} else {
		defer cloudLogger.Close()
	}

	if err := run(ctx, config, cloudLogger, *forceRefresh, *graphOutput, *graphYear, *annualGoal); err != nil {
		log.Fatal("Application error:", err)
	}
}

func run(ctx context.Context, config *Config, cloudLogger *CloudLogger, forceRefresh bool, graphOutput string, graphYear int, annualGoal float64) error {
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

	if graphOutput != "" {
		if err := generateMileageProgressGraph(config, graphOutput, graphYear, annualGoal, forceRefresh); err != nil {
			return fmt.Errorf("failed to generate mileage progress graph: %w", err)
		}
		log.Infof("Mileage progress graph written to %s", graphOutput)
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

	accessToken, err := getStravaAccessToken(config)
	if err != nil {
		return 0, err
	}

	// Create a new request
	req, err := http.NewRequest("GET", stravaURL, nil)
	if err != nil {
		log.Error("Error creating the request:", err)
		return 0, err
	}

	// Add the authorization header
	req.Header.Add("Authorization", "Bearer "+accessToken)

	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(req)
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

func getStravaAccessToken(config *Config) (string, error) {
	data := url.Values{}
	data.Set("client_id", config.StravaClientID)
	data.Set("client_secret", config.StravaClientSecret)
	data.Set("grant_type", "refresh_token")
	data.Set("refresh_token", config.StravaRefreshToken)

	req, err := http.NewRequest("POST", config.StravaOAuthBase, bytes.NewBufferString(data.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Add("Content-Type", "application/x-www-form-urlencoded")

	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(req)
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
		log.Error("Access token is missing or invalid.")
		return "", errors.New("access token is missing or invalid")
	}

	return accessToken, nil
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

func loadPelotonActivities(pelotonOutputFile string, targetYear int) ([]MileageActivity, error) {
	file, err := os.Open(pelotonOutputFile)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	reader := csv.NewReader(file)
	headers, err := reader.Read()
	if err != nil {
		return nil, err
	}

	timestampIndex := findColumnIndex(headers, "Workout Timestamp")
	if timestampIndex == -1 {
		return nil, errors.New("workout timestamp column not found")
	}

	distanceIndex := findColumnIndex(headers, "Distance (mi)")
	if distanceIndex == -1 {
		return nil, errors.New("distance (mi) column not found")
	}

	var activities []MileageActivity
	for {
		record, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		if len(record) <= timestampIndex || len(record) <= distanceIndex || record[distanceIndex] == "" {
			continue
		}

		workoutTime, err := parsePelotonWorkoutTime(record[timestampIndex])
		if err != nil {
			log.Warnf("Skipping workout with unparseable timestamp %q: %v", record[timestampIndex], err)
			continue
		}
		if targetYear != 0 && workoutTime.Year() != targetYear {
			continue
		}

		distance, err := strconv.ParseFloat(record[distanceIndex], 64)
		if err != nil {
			log.Warnf("Skipping workout with unparseable distance %q: %v", record[distanceIndex], err)
			continue
		}
		if distance <= 0 {
			continue
		}

		activities = append(activities, MileageActivity{
			Date:          workoutTime,
			DistanceMiles: distance,
		})
	}

	return activities, nil
}

func buildSourceProgress(name string, activities []MileageActivity) SourceProgress {
	dailyMiles := map[int]float64{}
	for _, activity := range activities {
		if activity.DistanceMiles <= 0 {
			continue
		}
		dailyMiles[activity.Date.YearDay()] += activity.DistanceMiles
	}
	return buildProgressFromDailyMiles(name, dailyMiles)
}

func buildProgressFromDailyMiles(name string, dailyMiles map[int]float64) SourceProgress {
	days := make([]int, 0, len(dailyMiles))
	for day := range dailyMiles {
		days = append(days, day)
	}
	sort.Ints(days)

	var cumulative float64
	points := make([]MileagePoint, 0, len(days))
	for _, day := range days {
		cumulative += dailyMiles[day]
		points = append(points, MileagePoint{
			DayOfYear:  day,
			Cumulative: math.Round(cumulative*100) / 100,
		})
	}

	return SourceProgress{
		Name:   name,
		Points: points,
		Total:  math.Round(cumulative*100) / 100,
	}
}

func combineProgress(name string, sources ...SourceProgress) SourceProgress {
	dailyTotals := map[int]float64{}
	for _, source := range sources {
		var previous float64
		for _, point := range source.Points {
			dailyTotals[point.DayOfYear] += point.Cumulative - previous
			previous = point.Cumulative
		}
	}

	return buildProgressFromDailyMiles(name, dailyTotals)
}

func parsePelotonWorkoutTime(value string) (time.Time, error) {
	value = strings.TrimSpace(value)
	if len(value) >= len("2006-01-02 15:04") {
		value = value[:len("2006-01-02 15:04")]
	}
	return time.ParseInLocation("2006-01-02 15:04", value, time.Local)
}

func filterActivitiesByYear(activities []MileageActivity, year int) []MileageActivity {
	filtered := make([]MileageActivity, 0, len(activities))
	for _, activity := range activities {
		if activity.Date.Year() == year {
			filtered = append(filtered, activity)
		}
	}
	return filtered
}

func filterActivitiesBeforeYear(activities []MileageActivity, year int) []MileageActivity {
	filtered := make([]MileageActivity, 0, len(activities))
	for _, activity := range activities {
		if activity.Date.Year() < year {
			filtered = append(filtered, activity)
		}
	}
	return filtered
}

func earliestActivityYear(activities []MileageActivity, fallbackYear int) int {
	earliest := fallbackYear
	for _, activity := range activities {
		if activity.Date.Year() < earliest {
			earliest = activity.Date.Year()
		}
	}
	return earliest
}

func predictionStartDay(targetYear int) int {
	now := time.Now()
	if targetYear < now.Year() {
		return daysInYear(targetYear)
	}
	if targetYear > now.Year() {
		return 1
	}
	return now.YearDay()
}

func daysInYear(year int) int {
	yearStart := time.Date(year, time.January, 1, 0, 0, 0, 0, time.Local)
	yearEnd := time.Date(year+1, time.January, 1, 0, 0, 0, 0, time.Local)
	return int(yearEnd.Sub(yearStart).Hours() / 24)
}

func projectProgress(currentActivities, historicalActivities []MileageActivity, targetYear int, startDay int) SourceProgress {
	currentProgress := buildSourceProgress("PROJECTED", currentActivities)
	currentByDay := cumulativeByDay(currentProgress)
	totalDays := daysInYear(targetYear)
	if startDay > totalDays {
		startDay = totalDays
	}
	if startDay < 1 {
		startDay = 1
	}
	currentAtStart := currentByDay[startDay]

	historicalByYear := map[int][]MileageActivity{}
	for _, activity := range historicalActivities {
		historicalByYear[activity.Date.Year()] = append(historicalByYear[activity.Date.Year()], activity)
	}

	var finalEstimates []float64
	remainingFractionsByDay := map[int][]float64{}
	for year, activities := range historicalByYear {
		progress := buildSourceProgress("HISTORICAL", activities)
		if progress.Total <= 0 {
			continue
		}

		historicalDays := daysInYear(year)
		comparableStartDay := startDay
		if comparableStartDay > historicalDays {
			comparableStartDay = historicalDays
		}
		byDay := cumulativeByDay(progress)
		historicalAtStart := byDay[comparableStartDay]
		if historicalAtStart <= 0 {
			continue
		}

		shareAtStart := historicalAtStart / progress.Total
		if shareAtStart <= 0 {
			continue
		}
		finalEstimates = append(finalEstimates, currentAtStart/shareAtStart)

		historicalRemaining := progress.Total - historicalAtStart
		if historicalRemaining <= 0 {
			continue
		}
		for day := startDay; day <= totalDays; day++ {
			historicalDay := day
			if historicalDay > historicalDays {
				historicalDay = historicalDays
			}
			fraction := (byDay[historicalDay] - historicalAtStart) / historicalRemaining
			if fraction < 0 {
				fraction = 0
			}
			if fraction > 1 {
				fraction = 1
			}
			remainingFractionsByDay[day] = append(remainingFractionsByDay[day], fraction)
		}
	}

	projectedFinal := estimateProjectedFinal(currentAtStart, startDay, totalDays, finalEstimates)
	projectedRemaining := projectedFinal - currentAtStart
	if projectedRemaining < 0 {
		projectedRemaining = 0
	}

	points := make([]MileagePoint, 0, totalDays)
	for day := 1; day <= totalDays; day++ {
		cumulative := currentByDay[day]
		if day > startDay {
			remainingFraction := average(remainingFractionsByDay[day])
			if len(remainingFractionsByDay[day]) == 0 {
				if totalDays == startDay {
					remainingFraction = 1
				} else {
					remainingFraction = float64(day-startDay) / float64(totalDays-startDay)
				}
			}
			cumulative = currentAtStart + projectedRemaining*remainingFraction
		}
		points = append(points, MileagePoint{
			DayOfYear:  day,
			Cumulative: roundMiles(cumulative),
		})
	}

	return SourceProgress{
		Name:   "PROJECTED",
		Points: points,
		Total:  points[len(points)-1].Cumulative,
	}
}

func estimateProjectedFinal(currentAtStart float64, startDay int, totalDays int, historicalEstimates []float64) float64 {
	if len(historicalEstimates) > 0 {
		sort.Float64s(historicalEstimates)
		mid := len(historicalEstimates) / 2
		if len(historicalEstimates)%2 == 0 {
			return (historicalEstimates[mid-1] + historicalEstimates[mid]) / 2
		}
		return historicalEstimates[mid]
	}
	if startDay <= 0 {
		return currentAtStart
	}
	return currentAtStart / (float64(startDay) / float64(totalDays))
}

func average(values []float64) float64 {
	if len(values) == 0 {
		return 0
	}
	var total float64
	for _, value := range values {
		total += value
	}
	return total / float64(len(values))
}

func combineProjectedProgress(targetYear int, sources ...SourceProgress) SourceProgress {
	totalDays := daysInYear(targetYear)
	sourceByDay := make([]map[int]float64, 0, len(sources))
	for _, source := range sources {
		sourceByDay = append(sourceByDay, cumulativeByDay(source))
	}

	points := make([]MileagePoint, 0, totalDays)
	for day := 1; day <= totalDays; day++ {
		var cumulative float64
		for _, byDay := range sourceByDay {
			cumulative += byDay[day]
		}
		points = append(points, MileagePoint{
			DayOfYear:  day,
			Cumulative: roundMiles(cumulative),
		})
	}

	return SourceProgress{
		Name:   "PROJECTED TOTAL",
		Points: points,
		Total:  points[len(points)-1].Cumulative,
	}
}

func loadOrFetchStravaActivities(config *Config, targetYear int, forceRefresh bool) ([]MileageActivity, error) {
	if !forceRefresh {
		activities, err := loadStravaActivitiesCache(config.StravaActivitiesOutputFile, targetYear)
		if err == nil {
			log.Infof("Using cached Strava activities (file: %s)", config.StravaActivitiesOutputFile)
			return activities, nil
		}
		log.Warnf("Could not use cached Strava activities: %v", err)
	}

	activities, err := callStravaActivitiesAPI(config, targetYear)
	if err != nil {
		return nil, err
	}
	if err := writeStravaActivitiesCache(config.StravaActivitiesOutputFile, targetYear, activities); err != nil {
		return nil, err
	}
	return activities, nil
}

func loadOrFetchStravaActivitiesForPrediction(config *Config, pelotonActivities []MileageActivity, targetYear int, forceRefresh bool) ([]MileageActivity, error) {
	if !forceRefresh {
		activities, err := loadStravaActivitiesCache(config.StravaActivitiesOutputFile, 0)
		if err == nil {
			log.Infof("Using cached Strava activities (file: %s)", config.StravaActivitiesOutputFile)
			return activities, nil
		}
		log.Warnf("Could not use cached Strava activities: %v", err)
	}

	startYear := earliestActivityYear(pelotonActivities, targetYear)
	var activities []MileageActivity
	for year := startYear; year <= targetYear; year++ {
		yearActivities, err := callStravaActivitiesAPI(config, year)
		if err != nil {
			return nil, err
		}
		activities = append(activities, yearActivities...)
	}
	if err := writeStravaActivitiesCache(config.StravaActivitiesOutputFile, 0, activities); err != nil {
		return nil, err
	}
	return activities, nil
}

func loadStravaActivitiesCache(filename string, targetYear int) ([]MileageActivity, error) {
	file, err := os.Open(filename)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	var cache StravaActivitiesCache
	if err := json.NewDecoder(file).Decode(&cache); err != nil {
		return nil, err
	}
	if targetYear != 0 && cache.Year != 0 && cache.Year != targetYear {
		return nil, fmt.Errorf("cache contains %d, not %d", cache.Year, targetYear)
	}

	activities := make([]MileageActivity, 0, len(cache.Activities))
	for _, cached := range cache.Activities {
		start, err := time.Parse(time.RFC3339, cached.StartDate)
		if err != nil {
			return nil, err
		}
		activities = append(activities, MileageActivity{
			Date:          start,
			DistanceMiles: cached.DistanceMiles,
		})
	}
	if targetYear != 0 {
		activities = filterActivitiesByYear(activities, targetYear)
	}
	return activities, nil
}

func writeStravaActivitiesCache(filename string, targetYear int, activities []MileageActivity) error {
	cache := StravaActivitiesCache{
		FetchedAt:  time.Now(),
		Year:       targetYear,
		Activities: make([]StravaCachedActivity, 0, len(activities)),
	}
	for _, activity := range activities {
		cache.Activities = append(cache.Activities, StravaCachedActivity{
			StartDate:     activity.Date.Format(time.RFC3339),
			DistanceMiles: math.Round(activity.DistanceMiles*100) / 100,
		})
	}

	body, err := json.MarshalIndent(cache, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filename, body, 0644)
}

func callStravaActivitiesAPI(config *Config, targetYear int) ([]MileageActivity, error) {
	log.Info("Calling the Strava activities API.")

	accessToken, err := getStravaAccessToken(config)
	if err != nil {
		return nil, err
	}

	after := time.Date(targetYear, time.January, 1, 0, 0, 0, 0, time.Local).Unix()
	before := time.Date(targetYear+1, time.January, 1, 0, 0, 0, 0, time.Local).Unix()
	client := &http.Client{Timeout: 30 * time.Second}

	var activities []MileageActivity
	for page := 1; ; page++ {
		stravaURL, err := url.Parse(config.StravaAPIBase + config.StravaActivitiesAPIPath)
		if err != nil {
			return nil, err
		}
		query := stravaURL.Query()
		query.Set("after", strconv.FormatInt(after, 10))
		query.Set("before", strconv.FormatInt(before, 10))
		query.Set("page", strconv.Itoa(page))
		query.Set("per_page", "200")
		stravaURL.RawQuery = query.Encode()

		req, err := http.NewRequest("GET", stravaURL.String(), nil)
		if err != nil {
			return nil, err
		}
		req.Header.Add("Authorization", "Bearer "+accessToken)

		resp, err := client.Do(req)
		if err != nil {
			return nil, err
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			body, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			return nil, fmt.Errorf("Strava activities API returned %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
		}

		var pageActivities []StravaAPIActivity
		decodeErr := json.NewDecoder(resp.Body).Decode(&pageActivities)
		closeErr := resp.Body.Close()
		if decodeErr != nil {
			return nil, decodeErr
		}
		if closeErr != nil {
			return nil, closeErr
		}
		if len(pageActivities) == 0 {
			break
		}

		for _, activity := range pageActivities {
			if !isStravaRide(activity) || activity.Distance <= 0 {
				continue
			}
			start, err := time.Parse(time.RFC3339, activity.StartDate)
			if err != nil {
				log.Warnf("Skipping Strava activity with unparseable start date %q: %v", activity.StartDate, err)
				continue
			}
			if start.Year() != targetYear {
				continue
			}
			activities = append(activities, MileageActivity{
				Date:          start,
				DistanceMiles: activity.Distance * 0.000621371,
			})
		}
	}

	return activities, nil
}

func isStravaRide(activity StravaAPIActivity) bool {
	activityType := strings.ToLower(activity.Type + " " + activity.SportType)
	return strings.Contains(activityType, "ride")
}

func generateMileageProgressGraph(config *Config, outputFile string, targetYear int, annualGoal float64, forceRefresh bool) error {
	pelotonActivities, err := loadPelotonActivities(config.PelotonOutputFile, targetYear)
	if err != nil {
		return err
	}
	stravaActivities, err := loadOrFetchStravaActivities(config, targetYear, forceRefresh)
	if err != nil {
		return err
	}

	pelotonProgress := buildSourceProgress("PELOTON", pelotonActivities)
	stravaProgress := buildSourceProgress("STRAVA", stravaActivities)
	totalProgress := combineProgress("TOTAL", pelotonProgress, stravaProgress)

	return renderMileageProgressGraph(outputFile, targetYear, annualGoal, pelotonProgress, stravaProgress, totalProgress)
}

func buildWebProgressData(config *Config, targetYear int, annualGoal float64, forceRefresh bool) (WebProgressResponse, error) {
	if annualGoal <= 0 {
		annualGoal = defaultAnnualMileageGoal
	}

	allPelotonActivities, err := loadPelotonActivities(config.PelotonOutputFile, 0)
	if err != nil {
		return WebProgressResponse{}, err
	}
	stravaActivities, err := loadOrFetchStravaActivitiesForPrediction(config, allPelotonActivities, targetYear, forceRefresh)
	if err != nil {
		return WebProgressResponse{}, err
	}

	pelotonActivities := filterActivitiesByYear(allPelotonActivities, targetYear)
	historicalPeloton := filterActivitiesBeforeYear(allPelotonActivities, targetYear)
	historicalStrava := filterActivitiesBeforeYear(stravaActivities, targetYear)
	stravaActivities = filterActivitiesByYear(stravaActivities, targetYear)

	pelotonProgress := buildSourceProgress("PELOTON", pelotonActivities)
	stravaProgress := buildSourceProgress("STRAVA", stravaActivities)
	totalProgress := combineProgress("TOTAL", pelotonProgress, stravaProgress)
	predictionStartDay := predictionStartDay(targetYear)
	pelotonProjection := projectProgress(pelotonActivities, historicalPeloton, targetYear, predictionStartDay)
	stravaProjection := projectProgress(stravaActivities, historicalStrava, targetYear, predictionStartDay)
	totalProjection := combineProjectedProgress(targetYear, pelotonProjection, stravaProjection)

	pelotonByDay := cumulativeByDay(pelotonProgress)
	stravaByDay := cumulativeByDay(stravaProgress)
	totalByDay := cumulativeByDay(totalProgress)
	projectedPelotonByDay := cumulativeByDay(pelotonProjection)
	projectedStravaByDay := cumulativeByDay(stravaProjection)
	projectedTotalByDay := cumulativeByDay(totalProjection)

	yearStart := time.Date(targetYear, time.January, 1, 0, 0, 0, 0, time.Local)
	yearEnd := time.Date(targetYear+1, time.January, 1, 0, 0, 0, 0, time.Local)
	daysInYear := int(yearEnd.Sub(yearStart).Hours() / 24)
	days := make([]WebProgressDay, 0, daysInYear)

	for day := 1; day <= daysInYear; day++ {
		date := yearStart.AddDate(0, 0, day-1)
		days = append(days, WebProgressDay{
			Date:             date.Format("2006-01-02"),
			DayOfYear:        day,
			Peloton:          roundMiles(pelotonByDay[day]),
			Strava:           roundMiles(stravaByDay[day]),
			Total:            roundMiles(totalByDay[day]),
			Goal:             roundMiles(annualGoal * float64(day) / float64(daysInYear)),
			ProjectedPeloton: roundMiles(projectedPelotonByDay[day]),
			ProjectedStrava:  roundMiles(projectedStravaByDay[day]),
			ProjectedTotal:   roundMiles(projectedTotalByDay[day]),
		})
	}

	return WebProgressResponse{
		Year:               targetYear,
		Goal:               annualGoal,
		PredictionStartDay: predictionStartDay,
		Days:               days,
		Totals: WebProgressTotals{
			Peloton: pelotonProgress.Total,
			Strava:  stravaProgress.Total,
			Total:   totalProgress.Total,
		},
		ProjectedTotals: WebProgressTotals{
			Peloton: pelotonProjection.Total,
			Strava:  stravaProjection.Total,
			Total:   totalProjection.Total,
		},
	}, nil
}

func cumulativeByDay(progress SourceProgress) map[int]float64 {
	byDay := map[int]float64{}
	pointIndex := 0
	current := 0.0
	for day := 1; day <= 366; day++ {
		for pointIndex < len(progress.Points) && progress.Points[pointIndex].DayOfYear == day {
			current = progress.Points[pointIndex].Cumulative
			pointIndex++
		}
		byDay[day] = current
	}
	return byDay
}

func roundMiles(value float64) float64 {
	return math.Round(value*100) / 100
}

func serveWebApp(config *Config, addr string, defaultYear int, annualGoal float64, forceRefresh bool) error {
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(w, mileageWebAppHTML)
	})
	mux.HandleFunc("/api/progress", func(w http.ResponseWriter, r *http.Request) {
		year := defaultYear
		if rawYear := r.URL.Query().Get("year"); rawYear != "" {
			parsedYear, err := strconv.Atoi(rawYear)
			if err != nil {
				http.Error(w, "invalid year", http.StatusBadRequest)
				return
			}
			year = parsedYear
		}

		goal := annualGoal
		if rawGoal := r.URL.Query().Get("goal"); rawGoal != "" {
			parsedGoal, err := strconv.ParseFloat(rawGoal, 64)
			if err != nil {
				http.Error(w, "invalid goal", http.StatusBadRequest)
				return
			}
			goal = parsedGoal
		}

		refresh := forceRefresh || r.URL.Query().Get("refresh") == "1"
		response, err := buildWebProgressData(config, year, goal, refresh)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(response); err != nil {
			log.Warn("Failed to encode web progress response:", err)
		}
	})

	log.Infof("Serving mileage web app at http://%s", addr)
	return http.ListenAndServe(addr, mux)
}

func renderMileageProgressGraph(outputFile string, targetYear int, annualGoal float64, pelotonProgress, stravaProgress, totalProgress SourceProgress) error {
	if annualGoal <= 0 {
		annualGoal = defaultAnnualMileageGoal
	}

	const (
		width        = 1200
		height       = 700
		leftMargin   = 90
		rightMargin  = 230
		topMargin    = 96
		bottomMargin = 82
	)

	img := image.NewRGBA(image.Rect(0, 0, width, height))
	fillRect(img, img.Bounds(), color.RGBA{R: 248, G: 250, B: 252, A: 255})

	plot := image.Rect(leftMargin, topMargin, width-rightMargin, height-bottomMargin)
	fillRect(img, plot, color.RGBA{R: 255, G: 255, B: 255, A: 255})

	maxMiles := math.Max(annualGoal, totalProgress.Total)
	maxMiles = math.Ceil(maxMiles/500) * 500

	axisColor := color.RGBA{R: 71, G: 85, B: 105, A: 255}
	gridColor := color.RGBA{R: 226, G: 232, B: 240, A: 255}
	drawLine(img, plot.Min.X, plot.Max.Y, plot.Max.X, plot.Max.Y, axisColor)
	drawLine(img, plot.Min.X, plot.Min.Y, plot.Min.X, plot.Max.Y, axisColor)

	for i := 0; i <= 5; i++ {
		y := plot.Max.Y - int(float64(plot.Dy())*(float64(i)/5))
		drawLine(img, plot.Min.X, y, plot.Max.X, y, gridColor)
		label := strconv.Itoa(int(maxMiles * float64(i) / 5))
		drawText(img, plot.Min.X-70, y-6, label, 2, axisColor)
	}

	monthLabels := []struct {
		day   int
		label string
	}{
		{1, "JAN"}, {32, "FEB"}, {61, "MAR"}, {92, "APR"}, {122, "MAY"}, {153, "JUN"},
		{183, "JUL"}, {214, "AUG"}, {245, "SEP"}, {275, "OCT"}, {306, "NOV"}, {336, "DEC"},
	}
	for _, month := range monthLabels {
		x := plot.Min.X + int(float64(plot.Dx())*(float64(month.day-1)/365))
		drawLine(img, x, plot.Min.Y, x, plot.Max.Y, gridColor)
		drawText(img, x-13, plot.Max.Y+22, month.label, 2, axisColor)
	}

	goalColor := color.RGBA{R: 71, G: 85, B: 105, A: 255}
	pelotonColor := color.RGBA{R: 0, G: 114, B: 178, A: 255}
	stravaColor := color.RGBA{R: 213, G: 94, B: 0, A: 255}
	totalColor := color.RGBA{R: 17, G: 24, B: 39, A: 255}
	solid := StrokePattern{}
	longDash := StrokePattern{Dash: 18, Gap: 10}
	shortDash := StrokePattern{Dash: 9, Gap: 7}
	dotted := StrokePattern{Dash: 2, Gap: 9}

	goalY := plot.Max.Y - int(float64(plot.Dy())*(annualGoal/maxMiles))
	drawPatternedLine(img, plot.Min.X, plot.Max.Y, plot.Max.X, goalY, 3, longDash, goalColor)
	drawProgressLine(img, plot, maxMiles, pelotonProgress, 4, shortDash, pelotonColor)
	drawProgressLine(img, plot, maxMiles, stravaProgress, 4, dotted, stravaColor)
	drawProgressLine(img, plot, maxMiles, totalProgress, 6, solid, totalColor)

	goalPercent := 0
	if annualGoal > 0 {
		goalPercent = int(math.Round(totalProgress.Total / annualGoal * 100))
	}
	drawText(img, 34, 28, fmt.Sprintf("%d MILEAGE PROGRESS", targetYear), 3, color.RGBA{R: 15, G: 23, B: 42, A: 255})
	drawText(img, 34, 56, fmt.Sprintf("TOTAL %d MI / GOAL %d MI / %d%%", int(math.Round(totalProgress.Total)), int(math.Round(annualGoal)), goalPercent), 2, color.RGBA{R: 71, G: 85, B: 105, A: 255})
	drawText(img, plot.Min.X+plot.Dx()/2-54, height-32, "DAY OF YEAR", 2, axisColor)

	legendX := plot.Max.X + 36
	legendY := plot.Min.Y + 8
	drawText(img, legendX, legendY, "CURRENT YEAR", 2, axisColor)
	legendY += 28
	drawLegendItem(img, legendX, legendY, totalColor, solid, fmt.Sprintf("TOTAL %d MI", int(math.Round(totalProgress.Total))), axisColor)
	legendY += 26
	drawLegendItem(img, legendX, legendY, pelotonColor, shortDash, fmt.Sprintf("PELOTON %d MI", int(math.Round(pelotonProgress.Total))), axisColor)
	legendY += 26
	drawLegendItem(img, legendX, legendY, stravaColor, dotted, fmt.Sprintf("STRAVA %d MI", int(math.Round(stravaProgress.Total))), axisColor)
	legendY += 26
	drawLegendItem(img, legendX, legendY, goalColor, longDash, fmt.Sprintf("GOAL %d MI", int(math.Round(annualGoal))), axisColor)

	out, err := os.Create(outputFile)
	if err != nil {
		return err
	}
	defer out.Close()

	return png.Encode(out, img)
}

func drawProgressLine(img *image.RGBA, plot image.Rectangle, maxMiles float64, progress SourceProgress, thickness int, pattern StrokePattern, lineColor color.RGBA) {
	var prevX, prevY int
	for i, point := range progress.Points {
		x := plot.Min.X + int(float64(plot.Dx())*(float64(point.DayOfYear-1)/365))
		y := plot.Max.Y - int(float64(plot.Dy())*(point.Cumulative/maxMiles))
		if i > 0 {
			drawPatternedLine(img, prevX, prevY, x, y, thickness, pattern, lineColor)
		}
		prevX, prevY = x, y
	}
}

func drawLegendItem(img *image.RGBA, x, y int, lineColor color.RGBA, pattern StrokePattern, label string, textColor color.RGBA) {
	drawPatternedLine(img, x, y+9, x+26, y+9, 4, pattern, lineColor)
	drawText(img, x+34, y, label, 2, textColor)
}

func drawPatternedLine(img *image.RGBA, x0, y0, x1, y1, thickness int, pattern StrokePattern, c color.RGBA) {
	if pattern.Dash <= 0 || pattern.Gap <= 0 {
		drawThickLine(img, x0, y0, x1, y1, thickness, c)
		return
	}

	dx := float64(x1 - x0)
	dy := float64(y1 - y0)
	distance := math.Hypot(dx, dy)
	if distance == 0 {
		return
	}

	stepX := dx / distance
	stepY := dy / distance
	drawDash := true
	progress := 0.0
	for progress < distance {
		segmentLength := float64(pattern.Gap)
		if drawDash {
			segmentLength = float64(pattern.Dash)
			startX := x0 + int(stepX*progress)
			startY := y0 + int(stepY*progress)
			endProgress := math.Min(progress+segmentLength, distance)
			endX := x0 + int(stepX*endProgress)
			endY := y0 + int(stepY*endProgress)
			drawThickLine(img, startX, startY, endX, endY, thickness, c)
		}
		progress += segmentLength
		drawDash = !drawDash
	}
}

func fillRect(img *image.RGBA, rect image.Rectangle, c color.RGBA) {
	for y := rect.Min.Y; y < rect.Max.Y; y++ {
		for x := rect.Min.X; x < rect.Max.X; x++ {
			img.SetRGBA(x, y, c)
		}
	}
}

func drawThickLine(img *image.RGBA, x0, y0, x1, y1, thickness int, c color.RGBA) {
	offset := thickness / 2
	for dx := -offset; dx <= offset; dx++ {
		for dy := -offset; dy <= offset; dy++ {
			drawLine(img, x0+dx, y0+dy, x1+dx, y1+dy, c)
		}
	}
}

func drawLine(img *image.RGBA, x0, y0, x1, y1 int, c color.RGBA) {
	dx := int(math.Abs(float64(x1 - x0)))
	dy := -int(math.Abs(float64(y1 - y0)))
	sx := -1
	if x0 < x1 {
		sx = 1
	}
	sy := -1
	if y0 < y1 {
		sy = 1
	}
	err := dx + dy

	for {
		setPixel(img, x0, y0, c)
		if x0 == x1 && y0 == y1 {
			break
		}
		e2 := 2 * err
		if e2 >= dy {
			err += dy
			x0 += sx
		}
		if e2 <= dx {
			err += dx
			y0 += sy
		}
	}
}

func setPixel(img *image.RGBA, x, y int, c color.RGBA) {
	if image.Pt(x, y).In(img.Bounds()) {
		img.SetRGBA(x, y, c)
	}
}

func drawText(img *image.RGBA, x, y int, text string, scale int, c color.RGBA) {
	cursor := x
	for _, r := range strings.ToUpper(text) {
		if r == ' ' {
			cursor += 4 * scale
			continue
		}
		glyph, ok := bitmapFont[r]
		if !ok {
			cursor += 4 * scale
			continue
		}
		for row, line := range glyph {
			for col, pixel := range line {
				if pixel != '1' {
					continue
				}
				fillRect(img, image.Rect(
					cursor+col*scale,
					y+row*scale,
					cursor+(col+1)*scale,
					y+(row+1)*scale,
				), c)
			}
		}
		cursor += 6 * scale
	}
}

var bitmapFont = map[rune][]string{
	'A': {"01110", "10001", "10001", "11111", "10001", "10001", "10001"},
	'B': {"11110", "10001", "10001", "11110", "10001", "10001", "11110"},
	'C': {"01111", "10000", "10000", "10000", "10000", "10000", "01111"},
	'D': {"11110", "10001", "10001", "10001", "10001", "10001", "11110"},
	'E': {"11111", "10000", "10000", "11110", "10000", "10000", "11111"},
	'F': {"11111", "10000", "10000", "11110", "10000", "10000", "10000"},
	'G': {"01111", "10000", "10000", "10111", "10001", "10001", "01111"},
	'H': {"10001", "10001", "10001", "11111", "10001", "10001", "10001"},
	'I': {"11111", "00100", "00100", "00100", "00100", "00100", "11111"},
	'J': {"00111", "00010", "00010", "00010", "10010", "10010", "01100"},
	'K': {"10001", "10010", "10100", "11000", "10100", "10010", "10001"},
	'L': {"10000", "10000", "10000", "10000", "10000", "10000", "11111"},
	'M': {"10001", "11011", "10101", "10101", "10001", "10001", "10001"},
	'N': {"10001", "11001", "10101", "10011", "10001", "10001", "10001"},
	'O': {"01110", "10001", "10001", "10001", "10001", "10001", "01110"},
	'P': {"11110", "10001", "10001", "11110", "10000", "10000", "10000"},
	'Q': {"01110", "10001", "10001", "10001", "10101", "10010", "01101"},
	'R': {"11110", "10001", "10001", "11110", "10100", "10010", "10001"},
	'S': {"01111", "10000", "10000", "01110", "00001", "00001", "11110"},
	'T': {"11111", "00100", "00100", "00100", "00100", "00100", "00100"},
	'U': {"10001", "10001", "10001", "10001", "10001", "10001", "01110"},
	'V': {"10001", "10001", "10001", "10001", "10001", "01010", "00100"},
	'W': {"10001", "10001", "10001", "10101", "10101", "10101", "01010"},
	'X': {"10001", "10001", "01010", "00100", "01010", "10001", "10001"},
	'Y': {"10001", "10001", "01010", "00100", "00100", "00100", "00100"},
	'Z': {"11111", "00001", "00010", "00100", "01000", "10000", "11111"},
	'0': {"01110", "10001", "10011", "10101", "11001", "10001", "01110"},
	'1': {"00100", "01100", "00100", "00100", "00100", "00100", "01110"},
	'2': {"01110", "10001", "00001", "00010", "00100", "01000", "11111"},
	'3': {"11110", "00001", "00001", "01110", "00001", "00001", "11110"},
	'4': {"00010", "00110", "01010", "10010", "11111", "00010", "00010"},
	'5': {"11111", "10000", "10000", "11110", "00001", "00001", "11110"},
	'6': {"01110", "10000", "10000", "11110", "10001", "10001", "01110"},
	'7': {"11111", "00001", "00010", "00100", "01000", "01000", "01000"},
	'8': {"01110", "10001", "10001", "01110", "10001", "10001", "01110"},
	'9': {"01110", "10001", "10001", "01111", "00001", "00001", "01110"},
	'-': {"00000", "00000", "00000", "11111", "00000", "00000", "00000"},
	'.': {"00000", "00000", "00000", "00000", "00000", "01100", "01100"},
	':': {"00000", "01100", "01100", "00000", "01100", "01100", "00000"},
	'/': {"00001", "00010", "00010", "00100", "01000", "01000", "10000"},
	'%': {"11001", "11010", "00010", "00100", "01000", "01011", "10011"},
}

const mileageWebAppHTML = `<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <title>Mileage Progress</title>
  <style>
    :root {
      --bg: #f4f1ec;
      --surface: #fffdfa;
      --ink: #111827;
      --muted: #667085;
      --line: #d8dde5;
      --total: #111827;
      --peloton: #0072b2;
      --strava: #d55e00;
      --goal: #526173;
      --accent: #0f766e;
      --shadow: 0 18px 44px rgba(17, 24, 39, 0.12);
    }

    * {
      box-sizing: border-box;
    }

    html {
      height: 100%;
    }

    body {
      margin: 0;
      height: 100%;
      min-width: 320px;
      color: var(--ink);
      background: var(--bg);
      font-family: Inter, ui-sans-serif, system-ui, -apple-system, BlinkMacSystemFont, "Segoe UI", sans-serif;
      overflow: hidden;
    }

    .page {
      width: min(1440px, calc(100% - 20px));
      height: 100vh;
      height: 100dvh;
      margin: 0 auto;
      padding: 10px 0 8px;
      display: flex;
      flex-direction: column;
      gap: 8px;
      min-height: 0;
    }

    .topbar {
      display: grid;
      grid-template-columns: 1fr auto;
      gap: 12px;
      align-items: center;
      flex: 0 0 auto;
    }

    h1 {
      margin: 0;
      font-size: 25px;
      line-height: 1;
      letter-spacing: 0;
    }

    .subtitle {
      margin: 4px 0 0;
      color: var(--muted);
      font-size: 13px;
    }

    .toolbar {
      display: flex;
      flex-wrap: wrap;
      justify-content: flex-end;
      gap: 8px;
      align-items: center;
    }

    .control {
      display: inline-flex;
      align-items: center;
      gap: 8px;
      height: 34px;
      padding: 0 10px;
      border: 1px solid #d3d8df;
      background: var(--surface);
      border-radius: 8px;
      box-shadow: 0 1px 1px rgba(17, 24, 39, 0.05);
      font-size: 13px;
      color: var(--ink);
    }

    .control input[type="checkbox"] {
      width: 16px;
      height: 16px;
      accent-color: var(--accent);
    }

    .control input[type="number"] {
      width: 84px;
      border: 0;
      outline: 0;
      background: transparent;
      color: var(--ink);
      font: inherit;
    }

    button {
      height: 34px;
      border: 1px solid #0f766e;
      background: #0f766e;
      color: #fff;
      border-radius: 8px;
      padding: 0 12px;
      font-weight: 700;
      cursor: pointer;
    }

    button:disabled {
      opacity: 0.65;
      cursor: progress;
    }

    button.is-loading {
      position: relative;
      padding-left: 36px;
      background: #115e59;
      border-color: #115e59;
    }

    button.is-loading::before {
      content: "";
      position: absolute;
      left: 13px;
      top: 50%;
      width: 14px;
      height: 14px;
      margin-top: -7px;
      border: 2px solid rgba(255, 255, 255, 0.42);
      border-top-color: #fff;
      border-radius: 50%;
      animation: spin 0.8s linear infinite;
    }

    .metrics {
      display: grid;
      grid-template-columns: repeat(4, minmax(0, 1fr));
      gap: 8px;
      flex: 0 0 auto;
    }

    .metric {
      min-height: 62px;
      background: var(--surface);
      border: 1px solid #ded9d1;
      border-radius: 8px;
      padding: 9px 12px;
      box-shadow: 0 2px 10px rgba(17, 24, 39, 0.05);
    }

    .metric-label {
      display: flex;
      align-items: center;
      gap: 8px;
      color: var(--muted);
      font-size: 12px;
      font-weight: 800;
      text-transform: uppercase;
    }

    .swatch {
      width: 18px;
      height: 4px;
      border-radius: 999px;
      background: currentColor;
    }

    .metric-value {
      margin-top: 5px;
      font-size: 22px;
      line-height: 1;
      font-weight: 800;
    }

    .chart-shell {
      position: relative;
      min-height: 0;
      flex: 1 1 auto;
      background: var(--surface);
      border: 1px solid #ded9d1;
      border-radius: 8px;
      box-shadow: var(--shadow);
      padding: 10px;
      overflow: hidden;
    }

    .chart-shell.is-loading .chart {
      opacity: 0.28;
      filter: saturate(0.6);
    }

    .refresh-overlay {
      position: absolute;
      inset: 18px;
      display: none;
      place-items: center;
      border-radius: 8px;
      background: rgba(255, 253, 250, 0.82);
      backdrop-filter: blur(3px);
      z-index: 3;
    }

    .chart-shell.is-loading .refresh-overlay {
      display: grid;
    }

    .refresh-panel {
      width: min(360px, calc(100% - 32px));
      padding: 18px;
      border: 1px solid #d3d8df;
      border-radius: 8px;
      background: var(--surface);
      box-shadow: 0 18px 44px rgba(17, 24, 39, 0.18);
      text-align: center;
    }

    .refresh-spinner {
      width: 34px;
      height: 34px;
      margin: 0 auto 12px;
      border: 4px solid #d6e3e0;
      border-top-color: var(--accent);
      border-radius: 50%;
      animation: spin 0.8s linear infinite;
    }

    .refresh-title {
      font-size: 16px;
      font-weight: 800;
    }

    .refresh-copy {
      margin-top: 6px;
      color: var(--muted);
      font-size: 13px;
    }

    .refresh-bar {
      position: relative;
      overflow: hidden;
      height: 6px;
      margin-top: 14px;
      border-radius: 999px;
      background: #e5e7eb;
    }

    .refresh-bar::before {
      content: "";
      position: absolute;
      top: 0;
      bottom: 0;
      left: -42%;
      width: 42%;
      border-radius: inherit;
      background: var(--accent);
      animation: loadingBar 1.15s ease-in-out infinite;
    }

    .chart {
      display: block;
      width: 100%;
      height: 100%;
      min-height: 0;
    }

    .tooltip {
      position: absolute;
      min-width: 210px;
      pointer-events: none;
      background: rgba(17, 24, 39, 0.94);
      color: #fff;
      border: 1px solid rgba(255, 255, 255, 0.12);
      border-radius: 8px;
      padding: 10px 12px;
      font-size: 13px;
      line-height: 1.45;
      box-shadow: 0 16px 30px rgba(17, 24, 39, 0.25);
      transform: translate(-50%, calc(-100% - 14px));
      display: none;
      z-index: 2;
    }

    .tooltip-title {
      font-weight: 800;
      margin-bottom: 6px;
    }

    .tooltip-row {
      display: flex;
      justify-content: space-between;
      gap: 18px;
    }

    .status {
      flex: 0 0 18px;
      min-height: 18px;
      color: var(--muted);
      font-size: 12px;
    }

    @keyframes spin {
      to {
        transform: rotate(360deg);
      }
    }

    @keyframes loadingBar {
      0% {
        left: -42%;
      }
      55% {
        left: 35%;
      }
      100% {
        left: 100%;
      }
    }

    @media (max-width: 900px) {
      .topbar {
        grid-template-columns: 1fr;
        align-items: start;
      }

      .toolbar {
        justify-content: flex-start;
      }

      .metrics {
        grid-template-columns: repeat(2, minmax(0, 1fr));
      }
    }

    @media (max-width: 560px) {
      .page {
        width: min(100% - 12px, 1440px);
        padding-top: 6px;
      }

      h1 {
        font-size: 22px;
      }

      .metrics {
        grid-template-columns: 1fr;
      }

      .chart-shell {
        padding: 8px;
      }
    }
  </style>
</head>
<body>
  <main class="page">
    <section class="topbar">
      <div>
        <h1 id="title">Mileage Progress</h1>
        <p class="subtitle" id="summary">Loading current-year mileage.</p>
      </div>
      <div class="toolbar">
        <label class="control"><input id="pelotonToggle" type="checkbox" checked> Peloton</label>
        <label class="control"><input id="stravaToggle" type="checkbox" checked> Strava</label>
        <label class="control"><input id="predictionToggle" type="checkbox" checked> Prediction</label>
        <label class="control">Goal <input id="goalInput" type="number" min="1" step="100" value="5000"></label>
        <button id="refreshButton" type="button">Refresh</button>
      </div>
    </section>

    <section class="metrics" aria-label="Mileage totals">
      <div class="metric">
        <div class="metric-label" style="color: var(--total)"><span class="swatch"></span>Total</div>
        <div class="metric-value" id="totalMetric">--</div>
      </div>
      <div class="metric">
        <div class="metric-label" style="color: var(--peloton)"><span class="swatch"></span>Peloton</div>
        <div class="metric-value" id="pelotonMetric">--</div>
      </div>
      <div class="metric">
        <div class="metric-label" style="color: var(--strava)"><span class="swatch"></span>Strava</div>
        <div class="metric-value" id="stravaMetric">--</div>
      </div>
      <div class="metric">
        <div class="metric-label" style="color: var(--goal)"><span class="swatch"></span>Goal</div>
        <div class="metric-value" id="goalMetric">--</div>
      </div>
    </section>

    <section class="chart-shell" id="chartShell">
      <div class="chart" id="chart" role="img" aria-label="Mileage progress chart"></div>
      <div class="refresh-overlay" id="refreshOverlay" aria-live="polite" aria-busy="true">
        <div class="refresh-panel">
          <div class="refresh-spinner"></div>
          <div class="refresh-title" id="refreshTitle">Refreshing mileage data</div>
          <div class="refresh-copy" id="refreshCopy">Pulling activity history and recalculating projections.</div>
          <div class="refresh-bar"></div>
        </div>
      </div>
    </section>
    <div class="status" id="status"></div>
  </main>

  <script src="https://cdn.jsdelivr.net/npm/echarts@5.5.1/dist/echarts.min.js"></script>
  <script>
    const state = {
      data: null,
      showPeloton: true,
      showStrava: true,
      showPrediction: true,
      loading: false
    };

    const chartEl = document.getElementById("chart");
    const chartShell = document.getElementById("chartShell");
    const pelotonToggle = document.getElementById("pelotonToggle");
    const stravaToggle = document.getElementById("stravaToggle");
    const predictionToggle = document.getElementById("predictionToggle");
    const goalInput = document.getElementById("goalInput");
    const refreshButton = document.getElementById("refreshButton");
    const statusEl = document.getElementById("status");
    const titleEl = document.getElementById("title");
    const summaryEl = document.getElementById("summary");
    const refreshTitle = document.getElementById("refreshTitle");
    const refreshCopy = document.getElementById("refreshCopy");
    const chart = window.echarts ? echarts.init(chartEl, null, { renderer: "canvas" }) : null;

    const colors = {
      total: "#111827",
      peloton: "#0072b2",
      strava: "#d55e00",
      goal: "#526173",
      grid: "#d8dde5",
      muted: "#667085",
      surface: "#fffdfa"
    };

    function currencyMiles(value) {
      return Math.round(value || 0).toLocaleString() + " mi";
    }

    function activeTotal(day) {
      return (state.showPeloton ? day.peloton : 0) + (state.showStrava ? day.strava : 0);
    }

    function projectedTotal(day) {
      return (state.showPeloton ? day.projectedPeloton : 0) + (state.showStrava ? day.projectedStrava : 0);
    }

    function actualCutoffIndex() {
      const now = new Date();
      if (state.data.year < now.getFullYear()) return state.data.days.length - 1;
      if (state.data.year > now.getFullYear()) return -1;
      const today = now.toISOString().slice(0, 10);
      let cutoff = -1;
      state.data.days.forEach((day, index) => {
        if (day.date <= today) cutoff = index;
      });
      return cutoff;
    }

    function valuesFor(key, projected) {
      if (!state.data) return [];
      const start = projected ? Math.max(0, state.data.predictionStartDay - 1) : 0;
      const end = projected ? state.data.days.length : Math.max(0, actualCutoffIndex() + 1);
      return state.data.days.slice(start, end).map((day) => {
        let value = day[key];
        if (key === "activeTotal") value = activeTotal(day);
        if (key === "projectedActiveTotal") value = projectedTotal(day);
        return [day.date, value, day];
      }).filter((point) => point[1] > 0);
    }

    function selectedCurrentDay() {
      const cutoff = actualCutoffIndex();
      return state.data.days[Math.max(0, cutoff)] || state.data.days[0];
    }

    function updateMetrics() {
      if (!state.data) return;
      const active = selectedCurrentDay();
      const selectedTotal = activeTotal(active);
      const percent = state.data.goal > 0 ? Math.round((selectedTotal / state.data.goal) * 100) : 0;
      const projectedTotalValue = (state.showPeloton ? state.data.projectedTotals.peloton : 0) + (state.showStrava ? state.data.projectedTotals.strava : 0);
      const projectedPercent = state.data.goal > 0 ? Math.round((projectedTotalValue / state.data.goal) * 100) : 0;

      document.getElementById("totalMetric").textContent = currencyMiles(selectedTotal);
      document.getElementById("pelotonMetric").textContent = state.showPeloton ? currencyMiles(active.peloton) : "hidden";
      document.getElementById("stravaMetric").textContent = state.showStrava ? currencyMiles(active.strava) : "hidden";
      document.getElementById("goalMetric").textContent = state.showPrediction ? percent + "% / " + projectedPercent + "%" : percent + "%";

      titleEl.textContent = state.data.year + " Mileage Progress";
      summaryEl.textContent = state.showPrediction
        ? currencyMiles(selectedTotal) + " so far, projected " + currencyMiles(projectedTotalValue) + " toward " + currencyMiles(state.data.goal)
        : currencyMiles(selectedTotal) + " toward " + currencyMiles(state.data.goal) + " annual goal";
    }

    function makeLine(name, data, color, width, dash, extra) {
      return Object.assign({
        name,
        type: "line",
        data,
        smooth: 0.18,
        showSymbol: false,
        symbol: "circle",
        symbolSize: 7,
        connectNulls: false,
        emphasis: {
          focus: "series",
          lineStyle: { width: width + 1 }
        },
        lineStyle: {
          color,
          width,
          type: dash || "solid",
          cap: "round",
          join: "round"
        },
        itemStyle: { color }
      }, extra || {});
    }

    function draw() {
      if (!state.data || !chart) return;
      updateMetrics();

      const activeValues = state.data.days.map((day) => Math.max(activeTotal(day), state.showPrediction ? projectedTotal(day) : 0));
      const maxMiles = Math.max(500, Math.ceil(Math.max(...activeValues, state.data.goal) / 500) * 500);
      const yearStart = state.data.year + "-01-01";
      const yearEnd = state.data.year + "-12-31";
      const series = [
        makeLine("Goal pace", state.data.days.map((day) => [day.date, day.goal, day]), colors.goal, 2.5, "dashed", { z: 1 })
      ];

      if (state.showPrediction) {
        if (state.showPeloton) series.push(makeLine("Peloton projection", valuesFor("projectedPeloton", true), "rgba(0,114,178,0.46)", 3, "dashed", { z: 2 }));
        if (state.showStrava) series.push(makeLine("Strava projection", valuesFor("projectedStrava", true), "rgba(213,94,0,0.50)", 3, "dotted", { z: 2 }));
        series.push(makeLine("Total projection", valuesFor("projectedActiveTotal", true), "rgba(17,24,39,0.48)", 4, "dashed", {
          z: 3,
          areaStyle: {
            opacity: 0.08,
            color: {
              type: "linear",
              x: 0,
              y: 0,
              x2: 0,
              y2: 1,
              colorStops: [
                { offset: 0, color: "rgba(17,24,39,0.22)" },
                { offset: 1, color: "rgba(17,24,39,0.00)" }
              ]
            }
          }
        }));
      }

      if (state.showPeloton) series.push(makeLine("Peloton", valuesFor("peloton", false), colors.peloton, 4, "dashed", { z: 5 }));
      if (state.showStrava) series.push(makeLine("Strava", valuesFor("strava", false), colors.strava, 4, "dotted", { z: 5 }));
      series.push(makeLine("Total", valuesFor("activeTotal", false), colors.total, 5.5, "solid", {
        z: 6,
        areaStyle: {
          opacity: 0.10,
          color: {
            type: "linear",
            x: 0,
            y: 0,
            x2: 0,
            y2: 1,
            colorStops: [
              { offset: 0, color: "rgba(15,118,110,0.26)" },
              { offset: 1, color: "rgba(15,118,110,0.00)" }
            ]
          }
        }
      }));

      chart.setOption({
        animation: true,
        animationDuration: 750,
        animationEasing: "cubicOut",
        backgroundColor: "transparent",
        color: [colors.total, colors.peloton, colors.strava, colors.goal],
        grid: { top: 22, right: 18, bottom: 46, left: 60, containLabel: false },
        tooltip: {
          trigger: "axis",
          axisPointer: {
            type: "cross",
            lineStyle: { color: "rgba(17,24,39,0.34)", type: "dashed" },
            label: { backgroundColor: colors.total }
          },
          backgroundColor: "rgba(17,24,39,0.94)",
          borderColor: "rgba(255,255,255,0.16)",
          textStyle: { color: "#fff", fontSize: 13 },
          extraCssText: "border-radius:8px;box-shadow:0 18px 36px rgba(17,24,39,0.25);",
          formatter: function(params) {
            const point = params.find((item) => item.data && item.data[2]);
            const day = point ? point.data[2] : null;
            if (!day) return "";
            const future = state.showPrediction && day.dayOfYear > state.data.predictionStartDay;
            const date = new Date(day.date + "T12:00:00").toLocaleDateString(undefined, { month: "short", day: "numeric", year: "numeric" });
            const rows = [
              ["Total", future ? projectedTotal(day) : activeTotal(day), colors.total],
              ["Peloton", state.showPeloton ? (future ? day.projectedPeloton : day.peloton) : 0, colors.peloton],
              ["Strava", state.showStrava ? (future ? day.projectedStrava : day.strava) : 0, colors.strava],
              ["Goal pace", day.goal, colors.goal]
            ];
            return "<strong>" + (future ? "Projected " : "") + date + "</strong>" +
              rows.map((row) => "<div style=\"display:flex;justify-content:space-between;gap:22px;margin-top:5px;\"><span><span style=\"display:inline-block;width:9px;height:9px;border-radius:50%;background:" + row[2] + ";margin-right:7px;\"></span>" + row[0] + "</span><b>" + currencyMiles(row[1]) + "</b></div>").join("");
          }
        },
        xAxis: {
          type: "time",
          min: yearStart,
          max: yearEnd,
          boundaryGap: false,
          axisLine: { lineStyle: { color: "#9aa4b2" } },
          axisTick: { show: false },
          splitLine: { show: true, lineStyle: { color: colors.grid } },
          axisLabel: {
            color: colors.muted,
            hideOverlap: true,
            formatter: function(value) {
              return new Date(value).toLocaleDateString(undefined, { month: "short" });
            }
          }
        },
        yAxis: {
          type: "value",
          min: 0,
          max: maxMiles,
          splitNumber: 5,
          axisLine: { show: true, lineStyle: { color: "#9aa4b2" } },
          axisTick: { show: false },
          splitLine: { lineStyle: { color: colors.grid } },
          axisLabel: {
            color: colors.muted,
            formatter: function(value) { return Math.round(value).toLocaleString(); }
          }
        },
        series
      }, true);
    }

    function setLoading(refresh, loading) {
      state.loading = loading;
      refreshButton.disabled = loading;
      refreshButton.classList.toggle("is-loading", loading);
      refreshButton.textContent = loading ? (refresh ? "Refreshing" : "Loading") : "Refresh";
      chartShell.classList.toggle("is-loading", loading);
      refreshTitle.textContent = refresh ? "Refreshing mileage data" : "Loading mileage data";
      refreshCopy.textContent = refresh
        ? "Pulling activity history and recalculating projections."
        : "Preparing the local chart from cached activity data.";
      statusEl.textContent = loading ? (refresh ? "Refreshing activity data..." : "Loading activity data...") : statusEl.textContent;
    }

    async function loadData(refresh) {
      if (!chart) {
        statusEl.textContent = "Chart framework failed to load. Check network access for ECharts.";
        return;
      }
      setLoading(refresh, true);
      try {
        const goal = Number(goalInput.value || 5000);
        const params = new URLSearchParams({ goal: String(goal) });
        if (refresh) params.set("refresh", "1");
        const response = await fetch("/api/progress?" + params.toString());
        if (!response.ok) throw new Error(await response.text());
        state.data = await response.json();
        goalInput.value = Math.round(state.data.goal);
        statusEl.textContent = "Updated " + new Date().toLocaleTimeString();
        draw();
      } catch (error) {
        statusEl.textContent = error.message || "Unable to load mileage data.";
      } finally {
        setLoading(refresh, false);
      }
    }

    pelotonToggle.addEventListener("change", () => {
      state.showPeloton = pelotonToggle.checked;
      draw();
    });
    stravaToggle.addEventListener("change", () => {
      state.showStrava = stravaToggle.checked;
      draw();
    });
    predictionToggle.addEventListener("change", () => {
      state.showPrediction = predictionToggle.checked;
      draw();
    });
    goalInput.addEventListener("change", () => loadData(false));
    refreshButton.addEventListener("click", () => loadData(true));
    window.addEventListener("resize", () => chart && chart.resize());

    loadData(false).then(() => chart && chart.resize());
  </script>
</body>
</html>`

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
