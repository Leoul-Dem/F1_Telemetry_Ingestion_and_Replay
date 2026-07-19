package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const maxErrorBody = 4096

type OpenF1Client struct {
	httpClient *http.Client
	maxRetries int
}

type APIError struct {
	StatusCode int
	URL        string
	Body       string
}

func (err *APIError) Error() string {
	return fmt.Sprintf("OpenF1 request %s returned HTTP %d: %s", err.URL, err.StatusCode, err.Body)
}

func NewOpenF1Client(timeout time.Duration, maxRetries int) *OpenF1Client {
	return &OpenF1Client{
		httpClient: &http.Client{Timeout: timeout},
		maxRetries: maxRetries,
	}
}

func (client *OpenF1Client) FetchSessions(ctx context.Context, year int) ([]Session, error) {
	params := url.Values{"year": {strconv.Itoa(year)}}
	var sessions []Session
	if err := client.fetchJSON(ctx, baseSessionsURL, params, &sessions); err != nil {
		return nil, fmt.Errorf("fetch sessions for %d: %w", year, err)
	}
	return sessions, nil
}

func (client *OpenF1Client) FetchSessionsAfter(ctx context.Context, date time.Time) ([]Session, error) {
	requestURL := sessionsAfterURL(date)
	var sessions []Session
	if err := client.fetchJSON(ctx, requestURL, nil, &sessions); err != nil {
		var apiError *APIError
		if errors.As(err, &apiError) && apiError.StatusCode == http.StatusNotFound {
			return nil, nil
		}
		return nil, fmt.Errorf("fetch sessions after %s: %w", date.UTC().Format(time.RFC3339), err)
	}
	return sessions, nil
}

func sessionsAfterURL(date time.Time) string {
	return fmt.Sprintf(
		"%s?date_start%%3E%s",
		baseSessionsURL,
		url.QueryEscape(date.UTC().Format(time.RFC3339Nano)),
	)
}

func (client *OpenF1Client) FetchSession(ctx context.Context, sessionKey int) (Session, error) {
	params := url.Values{"session_key": {strconv.Itoa(sessionKey)}}
	var sessions []Session
	if err := client.fetchJSON(ctx, baseSessionsURL, params, &sessions); err != nil {
		return Session{}, fmt.Errorf("fetch session %d: %w", sessionKey, err)
	}
	if len(sessions) == 0 {
		return Session{}, fmt.Errorf("session %d not found", sessionKey)
	}
	return sessions[0], nil
}

func (client *OpenF1Client) FetchAppearances(ctx context.Context, sessionKey int) ([]Appearance, error) {
	params := url.Values{"session_key": {strconv.Itoa(sessionKey)}}
	var appearances []Appearance
	if err := client.fetchJSON(ctx, baseAppearanceURL, params, &appearances); err != nil {
		return nil, fmt.Errorf("fetch appearances for session %d: %w", sessionKey, err)
	}
	return appearances, nil
}

func (client *OpenF1Client) FetchSessionResults(ctx context.Context, sessionKey int) ([]SessionResults, error) {
	params := url.Values{"session_key": {strconv.Itoa(sessionKey)}}
	var results []SessionResults
	if err := client.fetchJSON(ctx, baseSessionResultURL, params, &results); err != nil {
		var apiError *APIError
		if errors.As(err, &apiError) && apiError.StatusCode == http.StatusNotFound {
			return nil, nil
		}
		return nil, fmt.Errorf("fetch results for session %d: %w", sessionKey, err)
	}
	return results, nil
}

func (client *OpenF1Client) FetchStartingGrid(ctx context.Context, sessionKey int) ([]StartingGrid, error) {
	params := url.Values{"session_key": {strconv.Itoa(sessionKey)}}
	var grid []StartingGrid
	if err := client.fetchJSON(ctx, baseStartingGridURL, params, &grid); err != nil {
		var apiError *APIError
		if errors.As(err, &apiError) && apiError.StatusCode == http.StatusNotFound {
			return nil, nil
		}
		return nil, fmt.Errorf("fetch starting grid for session %d: %w", sessionKey, err)
	}
	return grid, nil
}

func (client *OpenF1Client) FetchStints(ctx context.Context, sessionKey int) ([]Stint, error) {
	params := url.Values{"session_key": {strconv.Itoa(sessionKey)}}
	var stints []Stint
	if err := client.fetchJSON(ctx, baseStintsURL, params, &stints); err != nil {
		var apiError *APIError
		if errors.As(err, &apiError) && apiError.StatusCode == http.StatusNotFound {
			return nil, nil
		}
		return nil, fmt.Errorf("fetch stints for session %d: %w", sessionKey, err)
	}
	return stints, nil
}

func (client *OpenF1Client) FetchPositions(
	ctx context.Context,
	sessionKey int,
	start time.Time,
	end time.Time,
) ([]PositionData, error) {
	requestURL := telemetryURL(basePositionURL, sessionKey, start, end)
	var positions []PositionData
	if err := client.fetchJSON(ctx, requestURL, nil, &positions); err != nil {
		var apiError *APIError
		if errors.As(err, &apiError) && apiError.StatusCode == http.StatusNotFound {
			return nil, nil
		}
		return nil, fmt.Errorf("fetch positions for session %d: %w", sessionKey, err)
	}
	return positions, nil
}

func (client *OpenF1Client) FetchCarData(
	ctx context.Context,
	sessionKey int,
	start time.Time,
	end time.Time,
) ([]CarData, error) {
	requestURL := telemetryURL(baseCarDataURL, sessionKey, start, end)
	var data []CarData
	if err := client.fetchJSON(ctx, requestURL, nil, &data); err != nil {
		var apiError *APIError
		if errors.As(err, &apiError) && apiError.StatusCode == http.StatusNotFound {
			return nil, nil
		}
		return nil, fmt.Errorf("fetch car data for session %d: %w", sessionKey, err)
	}
	return data, nil
}

func (client *OpenF1Client) FetchLocations(
	ctx context.Context,
	sessionKey int,
	start time.Time,
	end time.Time,
) ([]LocationPoint, error) {
	requestURL := telemetryURL(baseLocationURL, sessionKey, start, end)
	var locations []LocationPoint
	if err := client.fetchJSON(ctx, requestURL, nil, &locations); err != nil {
		var apiError *APIError
		if errors.As(err, &apiError) && apiError.StatusCode == http.StatusNotFound {
			return nil, nil
		}
		return nil, fmt.Errorf("fetch locations for session %d: %w", sessionKey, err)
	}
	return locations, nil
}

func (client *OpenF1Client) FetchIntervals(
	ctx context.Context,
	sessionKey int,
	start time.Time,
	end time.Time,
) ([]Interval, error) {
	requestURL := telemetryURL(baseIntervalURL, sessionKey, start, end)
	var intervals []Interval
	if err := client.fetchJSON(ctx, requestURL, nil, &intervals); err != nil {
		var apiError *APIError
		if errors.As(err, &apiError) && apiError.StatusCode == http.StatusNotFound {
			return nil, nil
		}
		return nil, fmt.Errorf("fetch intervals for session %d: %w", sessionKey, err)
	}
	return intervals, nil
}

// OpenF1 comparison filters use query fragments such as date>=TIMESTAMP rather
// than conventional key=value parameters, so operators must be encoded manually.
func telemetryURL(endpoint string, sessionKey int, start, end time.Time) string {
	return fmt.Sprintf(
		"%s?session_key=%d&date%%3E%%3D%s&date%%3C%s",
		endpoint,
		sessionKey,
		url.QueryEscape(start.UTC().Format(time.RFC3339Nano)),
		url.QueryEscape(end.UTC().Format(time.RFC3339Nano)),
	)
}

func (client *OpenF1Client) fetchJSON(
	ctx context.Context,
	endpoint string,
	params url.Values,
	target any,
) error {
	requestURL := endpoint
	if encoded := params.Encode(); encoded != "" {
		requestURL += "?" + encoded
	}

	for attempt := 0; ; attempt++ {
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, requestURL, nil)
		if err != nil {
			return fmt.Errorf("create request: %w", err)
		}
		request.Header.Set("Accept", "application/json")
		request.Header.Set("User-Agent", "f1-telemetry-ingestor/1.0")

		response, err := client.httpClient.Do(request)
		if err != nil {
			if attempt < client.maxRetries && ctx.Err() == nil {
				if err := waitForRetry(ctx, retryDelay(attempt, "")); err != nil {
					return err
				}
				continue
			}
			return fmt.Errorf("request %s: %w", requestURL, err)
		}

		if response.StatusCode >= 200 && response.StatusCode < 300 {
			decodeErr := json.NewDecoder(response.Body).Decode(target)
			closeErr := response.Body.Close()
			if decodeErr != nil {
				return fmt.Errorf("decode %s: %w", requestURL, decodeErr)
			}
			if closeErr != nil {
				return fmt.Errorf("close response body: %w", closeErr)
			}
			return nil
		}

		body, _ := io.ReadAll(io.LimitReader(response.Body, maxErrorBody))
		_ = response.Body.Close()
		if retryableStatus(response.StatusCode) && attempt < client.maxRetries {
			if err := waitForRetry(ctx, retryDelay(attempt, response.Header.Get("Retry-After"))); err != nil {
				return err
			}
			continue
		}
		return &APIError{
			StatusCode: response.StatusCode,
			URL:        requestURL,
			Body:       strings.TrimSpace(string(body)),
		}
	}
}

func retryableStatus(statusCode int) bool {
	return statusCode == http.StatusTooManyRequests || statusCode >= http.StatusInternalServerError
}

func retryDelay(attempt int, retryAfter string) time.Duration {
	if seconds, err := strconv.Atoi(retryAfter); err == nil && seconds > 0 {
		return time.Duration(seconds) * time.Second
	}
	delay := time.Second << attempt
	if delay > 30*time.Second {
		return 30 * time.Second
	}
	return delay
}

func waitForRetry(ctx context.Context, delay time.Duration) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
