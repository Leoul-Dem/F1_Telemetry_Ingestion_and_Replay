package main

const (
	baseSessionsURL      = "https://api.openf1.org/v1/sessions"
	baseAppearanceURL    = "https://api.openf1.org/v1/drivers"
	baseSessionResultURL = "https://api.openf1.org/v1/session_result"
	baseStartingGridURL  = "https://api.openf1.org/v1/starting_grid"
	baseStintsURL        = "https://api.openf1.org/v1/stints"
	basePositionURL      = "https://api.openf1.org/v1/position"
	baseCarDataURL       = "https://api.openf1.org/v1/car_data"
	baseLocationURL      = "https://api.openf1.org/v1/location"
	baseIntervalURL      = "https://api.openf1.org/v1/intervals"
)

// same shape as https://openf1.org/docs/#sessions
type Session struct {
	CircuitKey       int    `json:"circuit_key"`
	CircuitShortName string `json:"circuit_short_name"`
	CountryCode      string `json:"country_code"`
	CountryKey       int    `json:"country_key"`
	CountryName      string `json:"country_name"`
	DateEnd          string `json:"date_end"`
	DateStart        string `json:"date_start"`
	GmtOffset        string `json:"gmt_offset"`
	IsCancelled      bool   `json:"is_cancelled"`
	Location         string `json:"location"`
	MeetingKey       int    `json:"meeting_key"`
	SessionKey       int    `json:"session_key"`
	SessionName      string `json:"session_name"`
	SessionType      string `json:"session_type"`
	Year             int    `json:"year"`
}

// same shape as https://openf1.org/docs/#drivers
type Appearance struct {
	BroadcastName string `json:"broadcast_name"`
	CountryCode   string `json:"country_code"`
	DriverNumber  int    `json:"driver_number"`
	FirstName     string `json:"first_name"`
	FullName      string `json:"full_name"`
	HeadshotURL   string `json:"headshot_url"`
	LastName      string `json:"last_name"`
	MeetingKey    int    `json:"meeting_key"`
	NameAcronym   string `json:"name_acronym"`
	SessionKey    int    `json:"session_key"`
	TeamColour    string `json:"team_colour"`
	TeamName      string `json:"team_name"`
}

// same shape as https://openf1.org/docs/#session-result
type SessionResults struct {
	DNF          bool `json:"dnf"`
	DNS          bool `json:"dns"`
	DSQ          bool `json:"dsq"`
	DriverNumber int  `json:"driver_number"`
	// Duration is a number for practice/race, or a three-element array for qualifying.
	Duration any `json:"duration"`
	// GapToLeader is a number or lap-gap string for practice/race, or a three-element array for qualifying.
	GapToLeader  any `json:"gap_to_leader"`
	MeetingKey   int `json:"meeting_key"`
	NumberOfLaps int `json:"number_of_laps"`
	Position     int `json:"position"`
	SessionKey   int `json:"session_key"`
}

// same shape as https://openf1.org/docs/#starting-grid
type StartingGrid struct {
	DriverNumber int      `json:"driver_number"`
	LapDuration  *float64 `json:"lap_duration"`
	MeetingKey   int      `json:"meeting_key"`
	Position     int      `json:"position"`
	SessionKey   int      `json:"session_key"`
}

// same shape as https://openf1.org/docs/#stints
type Stint struct {
	Compound       string `json:"compound"`
	DriverNumber   int    `json:"driver_number"`
	LapEnd         *int   `json:"lap_end"`
	LapStart       int    `json:"lap_start"`
	MeetingKey     int    `json:"meeting_key"`
	SessionKey     int    `json:"session_key"`
	StintNumber    int    `json:"stint_number"`
	TyreAgeAtStart *int   `json:"tyre_age_at_start"`
}

// same shape as https://openf1.org/docs/#position
type PositionData struct {
	Date         string `json:"date"`
	DriverNumber int    `json:"driver_number"`
	MeetingKey   int    `json:"meeting_key"`
	Position     int    `json:"position"`
	SessionKey   int    `json:"session_key"`
}

// same shape as https://openf1.org/docs/#car-data
type CarData struct {
	Brake        int    `json:"brake"`
	Date         string `json:"date"`
	DriverNumber int    `json:"driver_number"`
	DRS          int    `json:"drs"`
	MeetingKey   int    `json:"meeting_key"`
	NGear        int    `json:"n_gear"`
	RPM          int    `json:"rpm"`
	SessionKey   int    `json:"session_key"`
	Speed        int    `json:"speed"`
	Throttle     int    `json:"throttle"`
}

// same shape as https://openf1.org/docs/#location
type LocationPoint struct {
	Date         string  `json:"date"`
	DriverNumber int     `json:"driver_number"`
	MeetingKey   int     `json:"meeting_key"`
	SessionKey   int     `json:"session_key"`
	X            float64 `json:"x"`
	Y            float64 `json:"y"`
	Z            float64 `json:"z"`
}

// same shape as https://openf1.org/docs/#intervals
type Interval struct {
	Date         string `json:"date"`
	DriverNumber int    `json:"driver_number"`
	// GapToLeader can be a number, lap-gap string, or null; IntervalValue can be a number or null.
	GapToLeader   any `json:"gap_to_leader"`
	IntervalValue any `json:"interval"`
	MeetingKey    int `json:"meeting_key"`
	SessionKey    int `json:"session_key"`
}
