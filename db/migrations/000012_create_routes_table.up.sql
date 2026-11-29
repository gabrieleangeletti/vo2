CREATE TYPE vo2.route_profile_type AS ENUM (
    'flat',
    'rolling',
    'summit',
    'out_and_back'
);

CREATE TABLE vo2.routes (
    id UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    name TEXT NOT NULL,
    description TEXT,

    canonical_route postgis.geometry(LineString, 4326) NOT NULL,
    waypoint_25_percent postgis.geometry(Point, 4326) NOT NULL,

    distance_meters NUMERIC NOT NULL,
    elevation_gain_meters NUMERIC NOT NULL,
    elevation_loss_meters NUMERIC NOT NULL,
    is_loop BOOLEAN NOT NULL,

    max_elevation_meters NUMERIC NOT NULL,
    min_elevation_meters NUMERIC NOT NULL,
    profile_type vo2.route_profile_type NOT NULL,

    created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP,
    deleted_at TIMESTAMP
);

CREATE TRIGGER set_routes_updated_time BEFORE
UPDATE
    ON vo2.routes FOR EACH ROW EXECUTE PROCEDURE vo2.set_updated_at_timestamp();

CREATE INDEX idx_routes_canonical_route ON vo2.routes USING GIST (canonical_route);

ALTER TABLE vo2.activities_endurance ADD COLUMN route_id UUID REFERENCES routes(id);
