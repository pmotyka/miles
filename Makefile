# Define the Go source file
SRC = miles.go

# Define the binary output name
BINARY = miles

# Build the Go program
build:
	go build -o $(BINARY) $(SRC)

# Test the Go program (assuming tests are in the same directory)
test:
	go test ./...

# Run the Go program
run: build
	./$(BINARY)

# Clean up the binary
clean:
	rm -f $(BINARY)

# Default target
all: build
