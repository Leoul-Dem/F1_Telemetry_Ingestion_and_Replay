-- Permanent IDs for drivers
CREATE TABLE drivers (
    driver_id integer PRIMARY KEY,
    first_name  text    NOT NULL,
    last_name  text    NOT NULL,
    broadcast_name  text    NOT NULL,
    headshot_url text,
    name_acronym text    NOT NULL
);

-- Permanent IDs for Teams
CREATE TABLE teams (
    team_id integer PRIMARY KEY,
    team_name text NOT NULL,
    team_color text
);

CREATE EXTENSION IF NOT EXISTS btree_gist;

CREATE TABLE drives_for (
    driver_id  integer NOT NULL
        REFERENCES drivers(driver_id),

    team_id    integer NOT NULL
        REFERENCES teams(team_id),

    start_date date NOT NULL,
    end_date   date,

    PRIMARY KEY (driver_id, team_id, start_date),

    CHECK (end_date IS NULL OR end_date > start_date),

    EXCLUDE USING gist (
        driver_id WITH =,
        daterange(
            start_date,
            COALESCE(end_date, 'infinity'::date),
            '[)'
        ) WITH &&
    )
);

-- Permanent IDs for Circuits
CREATE TABLE circuits (
    circuit_id integer PRIMARY KEY,
    circuit_name text NOT NULL,
    circuit_short_name text NOT NULL,
    location text NOT NULL,
    country_name text NOT NULL,
    country_code varchar(3),
    country_flag_url text,
    circuit_image_url text
);

CREATE TYPE session_t AS ENUM (
    'Practice',
    'Qualifying',
    'Race',
    'Sprint Qualifying',
    'Sprint'
);

CREATE TABLE sessions (
    session_id integer PRIMARY KEY,
    circuit_id integer NOT NULL,
    session_type session_t NOT NULL,
    date_start timestamptz NOT NULL,
    date_end timestamptz,
    year smallint NOT NULL,
    
    FOREIGN KEY (circuit_id) REFERENCES circuits(circuit_id),

    CHECK (date_end IS NULL OR date_end >= date_start),
    CHECK (year BETWEEN 1950 and 2200)
    
);

CREATE INDEX sessions_circuit_date_idx on sessions(circuit_id, date_start);

CREATE INDEX sesssions_year_type_idx on sessions (year, session_type, date_start);

CREATE TABLE session_drivers (
    driver_id integer NOT NULL,
    session_id integer NOT NULL,
    team_id integer,
    driver_number smallint NOT NULL,

    PRIMARY KEY (session_id, driver_id),
    UNIQUE (session_id, driver_number),
    
    FOREIGN KEY (driver_id) REFERENCES drivers(driver_id),
    FOREIGN KEY (session_id) REFERENCES sessions(session_id) ON DELETE CASCADE,
    FOREIGN KEY (team_id) REFERENCES teams(team_id),

    CHECK (driver_number BETWEEN 0 AND 999)
);


CREATE TABLE location_point (
    session_id integer NOT NULL,
    driver_id integer NOT NULL,
    observed_at timestamptz NOT NULL,
    x float8,
    y float8,
    z float8,

    PRIMARY KEY (session_id, driver_id, observed_at),
    FOREIGN KEY (session_id, driver_id) 
        REFERENCES session_drivers(session_id, driver_id)
        ON DELETE CASCADE
);

CREATE INDEX location_session_time_idx ON location_point (session_id, observed_at);

CREATE TABLE car_data (
    session_id integer NOT NULL,
    driver_id integer NOT NULL,
    observed_at timestamptz NOT NULL,
    speed smallint NOT NULL,
    rpm smallint NOT NULL,
    n_gear smallint NOT NULL,
    throttle smallint NOT NULL,
    brake smallint NOT NULL,

    PRIMARY KEY (session_id, driver_id, observed_at),
    FOREIGN KEY (session_id, driver_id) 
        REFERENCES session_drivers(session_id, driver_id)
        ON DELETE CASCADE,

    CHECK (speed BETWEEN 0 AND 600),
    CHECK (rpm BETWEEN 0 AND 15000),
    CHECK (n_gear BETWEEN -1 and 20),
    CHECK (throttle BETWEEN 0 AND 100),
    CHECK (brake BETWEEN 0 AND 100)
);

CREATE INDEX car_data_session_time_idx ON car_data (session_id, observed_at);