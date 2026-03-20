package services

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"strconv"
	"strings"
	"time"

	"realtime-flight-monitor/models"
)

const adsbURL = "https://api.adsb.lol/v2/lat/0/lon/0/dist/20000"

var ErrRateLimited = errors.New("adsb: rate limited (429)")

// adsbAircraft matches the per-aircraft object returned by api.adsb.lol.
// alt_baro is either a float64 (altitude in feet) or the string "ground",
// so it must be decoded as interface{}.
type adsbAircraft struct {
	Hex      string      `json:"hex"`
	Flight   string      `json:"flight"`
	Lat      *float64    `json:"lat"`
	Lon      *float64    `json:"lon"`
	AltBaro  interface{} `json:"alt_baro"`  // float64 (ft) | "ground" | nil
	GS       *float64    `json:"gs"`        // ground speed, knots
	Track    *float64    `json:"track"`     // heading, degrees
	BaroRate *float64    `json:"baro_rate"` // vertical rate, ft/min
	Squawk   *string     `json:"squawk"`
}

type adsbResponse struct {
	Aircraft []adsbAircraft `json:"ac"`
	Now      float64        `json:"now"`
}

func FetchFlights(client *http.Client, maxFlights int) ([]models.Flight, error) {
	var lastErr error
	for attempt := 0; attempt < 2; attempt++ {
		if attempt > 0 {
			time.Sleep(2 * time.Second)
		}
		flights, err := fetchOnce(client, maxFlights)
		if err == nil {
			return flights, nil
		}
		if errors.Is(err, ErrRateLimited) {
			return nil, err
		}
		lastErr = err
	}
	return nil, lastErr
}

func fetchOnce(client *http.Client, maxFlights int) ([]models.Flight, error) {
	req, err := http.NewRequest(http.MethodGet, adsbURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "realtime-flight-monitor/1.0")
	req.Header.Set("Accept", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("adsb fetch: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusTooManyRequests {
		return nil, ErrRateLimited
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("adsb returned status %d", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	var raw adsbResponse
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("adsb unmarshal: %w", err)
	}

	all := make([]models.Flight, 0, len(raw.Aircraft))
	for _, ac := range raw.Aircraft {
		f, ok := parseAircraft(ac)
		if !ok {
			continue
		}
		all = append(all, f)
	}

	rand.Shuffle(len(all), func(i, j int) { all[i], all[j] = all[j], all[i] })
	if len(all) > maxFlights {
		all = all[:maxFlights]
	}
	return all, nil
}

// icaoToCountry maps an ICAO 24-bit hex address to its registration country.
// ICAO allocates contiguous blocks of hex addresses to each country;
// see ICAO Doc 9303 / Annex 10 for the authoritative list.
func icaoToCountry(hex string) string {
	n, err := strconv.ParseInt(strings.ToLower(hex), 16, 64)
	if err != nil {
		return ""
	}
	type block struct {
		lo, hi int64
		name   string
	}
	// Sorted by lo for readability; linear scan is fine for ~60 entries.
	blocks := []block{
		// Africa
		{0x008000, 0x00FFFF, "South Africa"},
		{0x010000, 0x017FFF, "Egypt"},
		{0x018000, 0x01FFFF, "Libya"},
		{0x020000, 0x027FFF, "Morocco"},
		{0x028000, 0x02FFFF, "Tunisia"},
		{0x040000, 0x043FFF, "Senegal"},
		{0x050000, 0x057FFF, "Algeria"},
		{0x060000, 0x067FFF, "Kenya"},
		{0x068000, 0x06FFFF, "Tanzania"},
		{0x070000, 0x077FFF, "Ethiopia"},
		{0x080000, 0x087FFF, "Nigeria"},
		{0x088000, 0x08FFFF, "Ghana"},
		// Middle East
		{0x340000, 0x37FFFF, "Iran"},
		{0x894000, 0x894FFF, "Israel"},
		{0x896000, 0x896FFF, "Lebanon"},
		{0x8A0000, 0x8AFFFF, "Saudi Arabia"},
		{0x8B0000, 0x8BFFFF, "Kuwait"},
		{0x8C0000, 0x8CFFFF, "Iraq"},
		{0x8D0000, 0x8DFFFF, "Jordan"},
		{0x8E0000, 0x8EFFFF, "United Arab Emirates"},
		{0x8F0000, 0x8FFFFF, "Qatar"},
		{0x900000, 0x9FFFFF, "India"},
		// Asia-Pacific
		{0x680000, 0x6FFFFF, "China"},
		{0x700000, 0x77FFFF, "China"},
		{0x780000, 0x7BFFFF, "Japan"},
		{0x7C0000, 0x7FFFFF, "Australia"},
		{0x800000, 0x83FFFF, "India"},
		{0xB00000, 0xB0FFFF, "Thailand"},
		{0xB10000, 0xB1FFFF, "Vietnam"},
		{0xB20000, 0xB2FFFF, "South Korea"},
		{0xB40000, 0xB4FFFF, "Philippines"},
		{0xB60000, 0xB6FFFF, "Indonesia"},
		{0xB80000, 0xB8FFFF, "Malaysia"},
		{0xB90000, 0xB9FFFF, "Singapore"},
		{0xC80000, 0xC8FFFF, "China"},
		// Russia / Central Asia
		{0x100000, 0x1FFFFF, "Russia"},
		{0x200000, 0x27FFFF, "Kazakhstan"},
		{0x280000, 0x28FFFF, "Uzbekistan"},
		// Europe
		{0x380000, 0x3BFFFF, "France"},
		{0x3C0000, 0x3FFFFF, "Germany"},
		{0x400000, 0x43FFFF, "United Kingdom"},
		{0x440000, 0x447FFF, "Austria"},
		{0x448000, 0x44FFFF, "Belgium"},
		{0x450000, 0x457FFF, "Bulgaria"},
		{0x458000, 0x45FFFF, "Denmark"},
		{0x460000, 0x467FFF, "Finland"},
		{0x468000, 0x46FFFF, "Greece"},
		{0x470000, 0x477FFF, "Hungary"},
		{0x478000, 0x47FFFF, "Norway"},
		{0x480000, 0x487FFF, "Netherlands"},
		{0x488000, 0x48FFFF, "Poland"},
		{0x490000, 0x497FFF, "Portugal"},
		{0x498000, 0x49FFFF, "Czechia"},
		{0x4A0000, 0x4AFFFF, "Romania"},
		{0x4B0000, 0x4BFFFF, "Sweden"},
		{0x4C0000, 0x4CFFFF, "Switzerland"},
		{0x4D0000, 0x4DFFFF, "Turkey"},
		{0x4E0000, 0x4EFFFF, "Serbia"},
		{0x4F0000, 0x4FFFF, "Croatia"},
		{0x500000, 0x5003FF, "Slovakia"},
		{0x501000, 0x5013FF, "Slovenia"},
		{0x501C00, 0x501FFF, "Bosnia and Herzegovina"},
		{0x504000, 0x5043FF, "North Macedonia"},
		{0x506000, 0x5063FF, "Estonia"},
		{0x508000, 0x5083FF, "Latvia"},
		{0x50C000, 0x50C3FF, "Lithuania"},
		{0x510000, 0x5103FF, "Ukraine"},
		{0x514000, 0x5143FF, "Belarus"},
		{0x518000, 0x5183FF, "Moldova"},
		{0x51C000, 0x51FFFF, "Georgia"},
		{0x600000, 0x6003FF, "Armenia"},
		{0x600800, 0x600BFF, "Azerbaijan"},
		// Americas
		{0x0C0000, 0x0C7FFF, "Mexico"},
		{0x0D0000, 0x0D7FFF, "Venezuela"},
		{0x0D8000, 0x0DFFFF, "Colombia"},
		{0x0E0000, 0x0E7FFF, "Ecuador"},
		{0x0E8000, 0x0EFFFF, "Peru"},
		{0x0F0000, 0x0F7FFF, "Argentina"},
		{0x0F8000, 0x0FFFFF, "Brazil"},
		{0xA00000, 0xAFFFFF, "United States"},
		{0xC00000, 0xC3FFFF, "Canada"},
		{0xE80000, 0xE80FFF, "Brazil"},
	}
	for _, b := range blocks {
		if n >= b.lo && n <= b.hi {
			return b.name
		}
	}
	return ""
}

func parseAircraft(ac adsbAircraft) (models.Flight, bool) {
	if ac.Lat == nil || ac.Lon == nil {
		return models.Flight{}, false
	}

	// alt_baro: "ground" string → skip; float64 → convert ft→m; nil → skip
	var baroAlt *float64
	switch v := ac.AltBaro.(type) {
	case string:
		return models.Flight{}, false // on ground
	case float64:
		m := v * 0.3048
		baroAlt = &m
	default:
		return models.Flight{}, false // no altitude data
	}

	callsign := strings.TrimSpace(ac.Flight)
	if callsign == "" {
		callsign = strings.ToUpper(ac.Hex)
	}

	// knots → m/s
	var velocity *float64
	if ac.GS != nil {
		v := *ac.GS * 0.514444
		velocity = &v
	}

	// ft/min → m/s
	var vertRate *float64
	if ac.BaroRate != nil {
		v := *ac.BaroRate * 0.00508
		vertRate = &v
	}

	return models.Flight{
		ICAO24:        ac.Hex,
		Callsign:      callsign,
		OriginCountry: icaoToCountry(ac.Hex),
		Longitude:     ac.Lon,
		Latitude:      ac.Lat,
		BaroAltitude:  baroAlt,
		Velocity:      velocity,
		TrueTrack:     ac.Track,
		VerticalRate:  vertRate,
		Squawk:        ac.Squawk,
	}, true
}
