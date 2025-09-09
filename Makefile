# Define the binary output name
BINARY = miles

# Build the Go program
build:
	go build -o $(BINARY) .

build-linux:
	GOOS=linux GOARCH=amd64 go build -o miles-linux .	

# Test the Go program
test:
	go test ./...

# Format the Go code
fmt:
	go fmt ./...

# Vet the Go code
vet:
	go vet ./...

# Run the Go program
run: build
	./$(BINARY) --force-refresh=true

# Clean up the binary
clean:
	rm -f $(BINARY)

# Default target
all: build
