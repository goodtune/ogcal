package main

import (
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"

	ics "github.com/arran4/golang-ical"
)

var (
	allDay     bool
	port       string
	urlFile    string
	calendarMu sync.RWMutex
	calendar   *ics.Calendar
	persons    map[string]bool
)

func init() {
	flag.BoolVar(&allDay, "all-day", false, "Convert time-bound events to all-day events")
	flag.StringVar(&port, "port", "3000", "Port to run the server on")
	flag.StringVar(&urlFile, "url-file", "url.txt", "File containing the webcal URL")
}

func main() {
	flag.Parse()

	// Read the webcal URL from file
	webcalURL, err := readWebcalURL(urlFile)
	if err != nil {
		log.Fatalf("Error reading URL file: %v", err)
	}

	// Initial fetch of calendar
	if err := fetchCalendar(webcalURL); err != nil {
		log.Fatalf("Error fetching calendar: %v", err)
	}

	// Start periodic refresh in background
	go func() {
		ticker := time.NewTicker(5 * time.Minute)
		defer ticker.Stop()
		for range ticker.C {
			if err := fetchCalendar(webcalURL); err != nil {
				log.Printf("Error refreshing calendar: %v", err)
			}
		}
	}()

	// Setup HTTP server
	http.HandleFunc("/", handleCalendar)

	log.Printf("Server starting on port %s", port)
	log.Printf("All-day mode: %v", allDay)
	log.Fatal(http.ListenAndServe(":"+port, nil))
}

func readWebcalURL(filename string) (string, error) {
	data, err := os.ReadFile(filename)
	if err != nil {
		return "", err
	}

	urlStr := strings.TrimSpace(string(data))
	// Convert webcal:// to https://
	urlStr = strings.Replace(urlStr, "webcal://", "https://", 1)
	return urlStr, nil
}

func fetchCalendar(urlStr string) error {
	log.Printf("Fetching calendar from %s", urlStr)

	resp, err := http.Get(urlStr)
	if err != nil {
		return fmt.Errorf("failed to fetch calendar: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("unexpected status code: %d", resp.StatusCode)
	}

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("failed to read response: %w", err)
	}

	cal, err := ics.ParseCalendar(strings.NewReader(string(data)))
	if err != nil {
		return fmt.Errorf("failed to parse calendar: %w", err)
	}

	// Extract all person names from the calendar
	personSet := make(map[string]bool)
	for _, event := range cal.Events() {
		summary := event.GetProperty(ics.ComponentPropertySummary)
		if summary != nil {
			names := extractPersonNames(summary.Value)
			for _, name := range names {
				personSet[name] = true
			}
		}
	}

	calendarMu.Lock()
	calendar = cal
	persons = personSet
	calendarMu.Unlock()

	log.Printf("Calendar updated. Found %d events and %d persons", len(cal.Events()), len(personSet))
	for person := range personSet {
		log.Printf("  - %s", person)
	}

	return nil
}

// extractPersonNames extracts person names from event summaries
// Assumes format like "Gary Reynolds - Meeting" or "Meeting (Gary Reynolds)"
func extractPersonNames(summary string) []string {
	var names []string

	// Pattern 1: "Name - Event" or "Name: Event"
	re1 := regexp.MustCompile(`^([A-Z][a-z]+(?:\s+[A-Z][a-z]+)+)\s*[-:]`)
	if matches := re1.FindStringSubmatch(summary); len(matches) > 1 {
		names = append(names, strings.TrimSpace(matches[1]))
	}

	// Pattern 2: "(Name)" or "[Name]"
	re2 := regexp.MustCompile(`[\(\[]([A-Z][a-z]+(?:\s+[A-Z][a-z]+)+)[\)\]]`)
	matches := re2.FindAllStringSubmatch(summary, -1)
	for _, match := range matches {
		if len(match) > 1 {
			names = append(names, strings.TrimSpace(match[1]))
		}
	}

	// Pattern 3: Multiple names separated by commas
	re3 := regexp.MustCompile(`([A-Z][a-z]+(?:\s+[A-Z][a-z]+)+)`)
	allMatches := re3.FindAllString(summary, -1)
	if len(allMatches) > 0 {
		for _, name := range allMatches {
			names = append(names, strings.TrimSpace(name))
		}
	}

	// Deduplicate
	seen := make(map[string]bool)
	var result []string
	for _, name := range names {
		if !seen[name] {
			seen[name] = true
			result = append(result, name)
		}
	}

	return result
}

func handleCalendar(w http.ResponseWriter, r *http.Request) {
	// Extract person name from URL path
	path := strings.TrimPrefix(r.URL.Path, "/")
	if path == "" {
		// List available persons
		calendarMu.RLock()
		defer calendarMu.RUnlock()

		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprintf(w, "<html><head><title>Available Calendars</title></head><body>")
		fmt.Fprintf(w, "<h1>Available Person Calendars</h1>")
		fmt.Fprintf(w, "<ul>")
		for person := range persons {
			encodedName := url.PathEscape(person)
			fmt.Fprintf(w, "<li><a href='/%s.ics'>%s</a></li>", encodedName, person)
		}
		fmt.Fprintf(w, "</ul>")
		fmt.Fprintf(w, "</body></html>")
		return
	}

	// Remove .ics extension if present
	personName := strings.TrimSuffix(path, ".ics")
	personName, err := url.PathUnescape(personName)
	if err != nil {
		http.Error(w, "Invalid person name", http.StatusBadRequest)
		return
	}

	calendarMu.RLock()
	defer calendarMu.RUnlock()

	if calendar == nil {
		http.Error(w, "Calendar not loaded", http.StatusServiceUnavailable)
		return
	}

	// Create a new calendar for this person
	personCal := ics.NewCalendar()
	personCal.SetMethod(ics.MethodPublish)
	personCal.SetProductId("-//ogcal//Personal Calendar//EN")
	personCal.SetName(fmt.Sprintf("%s's Calendar", personName))
	personCal.SetDescription(fmt.Sprintf("Filtered calendar for %s", personName))

	// Filter events for this person
	eventCount := 0
	for _, event := range calendar.Events() {
		summary := event.GetProperty(ics.ComponentPropertySummary)
		if summary == nil {
			continue
		}

		names := extractPersonNames(summary.Value)
		matchesPerson := false
		for _, name := range names {
			if strings.EqualFold(name, personName) {
				matchesPerson = true
				break
			}
		}

		if !matchesPerson {
			continue
		}

		// Clone the event
		newEvent := personCal.AddEvent(event.Id())

		// Copy all properties
		for _, prop := range event.Properties {
			newEvent.SetProperty(ics.ComponentProperty(prop.IANAToken), prop.Value)
		}

		// If all-day mode is enabled, convert to all-day event
		if allDay {
			dtstart := event.GetProperty(ics.ComponentPropertyDtStart)
			dtend := event.GetProperty(ics.ComponentPropertyDtEnd)

			if dtstart != nil {
				// Parse the start time
				startTime, err := time.Parse("20060102T150405Z", dtstart.Value)
				if err == nil {
					// Set as all-day event (just date, no time)
					dateOnly := startTime.Format("20060102")
					newEvent.SetProperty(ics.ComponentPropertyDtStart, dateOnly, ics.WithValue("DATE"))
				}
			}

			if dtend != nil {
				// Parse the end time
				endTime, err := time.Parse("20060102T150405Z", dtend.Value)
				if err == nil {
					// For all-day events, end date is exclusive, so we use the same day
					dateOnly := endTime.Format("20060102")
					newEvent.SetProperty(ics.ComponentPropertyDtEnd, dateOnly, ics.WithValue("DATE"))
				}
			}
		}

		eventCount++
	}

	log.Printf("Serving calendar for '%s' with %d events", personName, eventCount)

	w.Header().Set("Content-Type", "text/calendar; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf("inline; filename=%s.ics", url.PathEscape(personName)))
	fmt.Fprint(w, personCal.Serialize())
}
