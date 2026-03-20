package models

// Flight is the canonical in-memory and over-the-wire representation.
// Pointer fields can be null in the OpenSky API response.
type Flight struct {
	ICAO24        string   `json:"icao24"`
	Callsign      string   `json:"callsign"`
	OriginCountry string   `json:"origin_country"`
	Longitude     *float64 `json:"longitude"`
	Latitude      *float64 `json:"latitude"`
	BaroAltitude  *float64 `json:"baro_altitude"`
	OnGround      bool     `json:"on_ground"`
	Velocity      *float64 `json:"velocity"`
	TrueTrack     *float64 `json:"true_track"`
	VerticalRate  *float64 `json:"vertical_rate"`
	GeoAltitude   *float64 `json:"geo_altitude"`
	Squawk        *string  `json:"squawk"`
	LastContact   int64    `json:"last_contact"`
}

// WSMessage is the envelope broadcast over WebSocket to all clients.
type WSMessage struct {
	Type    string   `json:"type"`    // always "flights"
	Flights []Flight `json:"flights"` // empty slice, never null
	Count   int      `json:"count"`
	At      int64    `json:"at"` // Unix timestamp of this snapshot
}
