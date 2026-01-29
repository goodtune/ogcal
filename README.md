# ogcal - Team Calendar Splitter

A Go program that takes a team calendar from a webcal URL and serves individual per-person calendars.

## Features

- Fetches calendar from webcal/ICS URLs
- Parses events and extracts person names from summaries
- Serves individual calendars filtered by person
- Optional `--all-day` mode to convert time-bound events to all-day events
- Auto-refreshes calendar every 5 minutes
- Simple single-binary deployment

## Installation

```bash
go build -o ogcal
```

## Usage

### Basic Usage

1. Create a `url.txt` file with your webcal URL:
```
https://example.com/calendar.ics
```

2. Run the server:
```bash
./ogcal
```

3. Access calendars at:
```
http://localhost:3000/Gary%20Reynolds.ics
```

### Command Line Options

- `--all-day`: Convert time-bound events (e.g., 10am-5pm) to all-day events
- `--port`: Port to run the server on (default: 3000)
- `--url-file`: File containing the webcal URL (default: url.txt)

### Examples

```bash
# Run with all-day conversion
./ogcal --all-day

# Run on a different port
./ogcal --port 8080

# Use a different URL file
./ogcal --url-file calendar-url.txt

# Combine options
./ogcal --all-day --port 8080
```

## How It Works

The program:

1. Reads the webcal URL from `url.txt`
2. Fetches and parses the ICS calendar
3. Extracts person names from event summaries using pattern matching
4. Serves an HTTP endpoint for each person's filtered calendar
5. Automatically refreshes the calendar every 5 minutes

### Person Name Extraction

The program looks for person names in event summaries using these patterns:

- "Name - Event" or "Name: Event" (e.g., "Gary Reynolds - Meeting")
- "(Name)" or "[Name]" (e.g., "Meeting (Gary Reynolds)")
- Any capitalized names in the summary

### Calendar Endpoints

- `http://localhost:3000/` - Lists all available person calendars
- `http://localhost:3000/{Person Name}.ics` - Individual calendar for that person

Person names in URLs are automatically URL-encoded (spaces become `%20`).

## Example

If your team calendar has these events:
- "Gary Reynolds - On Call"
- "Jane Smith - Support Rotation"
- "Gary Reynolds - Incident Response"

The server will create two endpoints:
- `http://localhost:3000/Gary%20Reynolds.ics` (2 events)
- `http://localhost:3000/Jane%20Smith.ics` (1 event)

## Deployment

Since this is a single Go binary with no dependencies, deployment is simple:

```bash
# Build
go build -o ogcal

# Copy binary and url.txt to your server
scp ogcal url.txt user@server:/path/to/app/

# Run (consider using systemd, supervisor, or Docker)
./ogcal --port 3000
```
