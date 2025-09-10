# Miles Aggregator Architecture

## File Structure

The application has been refactored from a single monolithic `miles.go` file into a modular structure:

### Core Files

- **`main.go`** - Application entry point and orchestration
- **`config.go`** - Configuration management and environment variable loading
- **`peloton.go`** - Peloton API client and data processing
- **`strava.go`** - Strava API client and OAuth token management
- **`tidbyt.go`** - Tidbyt JSON generation and formatting
- **`storage.go`** - Google Cloud Storage operations
- **`logger.go`** - Google Cloud Logging functionality
- **`utils.go`** - Utility functions (file age checking, CSV parsing)

### Benefits of This Structure

1. **Separation of Concerns**: Each file has a single responsibility
2. **Testability**: Individual components can be unit tested in isolation
3. **Maintainability**: Changes to one API don't affect others
4. **Readability**: Smaller, focused files are easier to understand
5. **Reusability**: Components can be reused or replaced independently

### Component Responsibilities

#### PelotonClient
- Fetches workout data from Peloton API
- Parses CSV response and calculates year-to-date miles
- Handles authentication via session cookies

#### StravaClient  
- Manages OAuth2 token refresh
- Fetches athlete statistics from Strava API
- Converts distance from meters to miles

#### TidbytGenerator
- Creates JSON structure for Tidbyt display
- Calculates percentages and formats data
- Handles file output

#### StorageClient
- Manages Google Cloud Storage uploads
- Handles authentication and error cases

#### CloudLogger
- Provides structured logging to Google Cloud
- Reuses client connections for efficiency

### Data Flow

```
main() 
  ├── LoadConfig()
  ├── NewCloudLogger()
  └── run()
      ├── PelotonClient.FetchActivities() (if needed)
      ├── PelotonClient.SummarizeDistance()
      ├── StravaClient.GetYearToDateMiles()
      ├── TidbytGenerator.GenerateJSON()
      └── StorageClient.UploadFile()
```

### Architecture Diagrams

- **`miles.mermaid`** - Detailed data flow showing the complete process from API calls to Tidbyt display
- **`components.mermaid`** - Component structure showing the modular architecture and dependencies

### Error Handling

All functions return errors that are properly wrapped with context using `fmt.Errorf()`. The main function handles all errors and logs them appropriately.

### Configuration

All configuration is centralized in the `Config` struct, loaded from environment variables with sensible defaults.