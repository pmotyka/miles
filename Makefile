# Define the Go source file
SRC = miles.go

# Define the binary output name
BINARY = miles

# Build the Go program
build:
	go build -o $(BINARY) $(SRC)

build-linux:
	GOOS=linux GOARCH=amd64 go build -o miles-linux $(SRC)	

# Test the Go program (assuming tests are in the same directory)
test:
	go test ./...

# Run the Go program
run: build
	./$(BINARY) --force-refresh=true

# Clean up the binary
clean:
	rm -f $(BINARY)

# Default target
all: build
