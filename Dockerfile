# Use the official Golang image to build the binary
FROM golang:1.24.0-bullseye AS builder

# Set the working directory inside the container
WORKDIR /app

# Copy the Go modules manifests
COPY go.mod go.sum ./

# Download Go modules
RUN go mod download

# Copy the source code
COPY . .

# Build the Go binary
RUN go build -o miles .

# Use a minimal image to run the binary
FROM debian:bullseye-slim

# Install ca-certificates, sleep, and printenv packages
RUN apt-get update && apt-get install -y ca-certificates procps coreutils && rm -rf /var/lib/apt/lists/*

# Set the working directory inside the container
WORKDIR /app

# Copy the binary from the builder stage
COPY --from=builder /app/miles ./

# Copy any required files (e.g., .env)
COPY .env ./
COPY google_cloud.json ./

# Command to run the binary
#CMD ["miles"]
CMD ["./miles"]