// Package geo resolves extracted street addresses to coordinates using the
// US Census Bureau geocoder (free, no API key, public-domain results).
// Results are cached in the store; an address is never re-geocoded.
package geo

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"mime/multipart"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	batchURL   = "https://geocoding.geo.census.gov/geocoder/locations/addressbatch"
	onelineURL = "https://geocoding.geo.census.gov/geocoder/locations/onelineaddress"
	benchmark  = "Public_AR_Current"
	userAgent  = "civicwatch/0.2 (civic meeting monitoring; +https://github.com/nicholasrossi0530/civicwatch)"
)

// Result is one geocoding outcome. Status is "match", "no_match", or "tie";
// Exact distinguishes exact from interpolated matches.
type Result struct {
	ID      string
	Status  string
	Matched string
	Lat     float64
	Lon     float64
	Exact   bool
}

// Row is one address to geocode. ID must be unique within a batch.
type Row struct {
	ID     string
	Street string
	City   string
	State  string
}

type Client struct {
	HTTP *http.Client
}

func New() *Client {
	return &Client{HTTP: &http.Client{Timeout: 5 * time.Minute}}
}

// Batch geocodes up to 10,000 rows in one request (the Census batch limit).
func (c *Client) Batch(ctx context.Context, rows []Row) ([]Result, error) {
	var csvBuf bytes.Buffer
	cw := csv.NewWriter(&csvBuf)
	for _, r := range rows {
		cw.Write([]string{r.ID, r.Street, r.City, r.State, ""})
	}
	cw.Flush()

	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, err := mw.CreateFormFile("addressFile", "addresses.csv")
	if err != nil {
		return nil, err
	}
	fw.Write(csvBuf.Bytes())
	mw.WriteField("benchmark", benchmark)
	mw.Close()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, batchURL, &body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("User-Agent", userAgent)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		return nil, fmt.Errorf("census batch: %s: %s", resp.Status, b)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 100<<20))
	if err != nil {
		return nil, err
	}
	return ParseBatchResponse(data)
}

// ParseBatchResponse parses the Census batch CSV. Exported so the format is
// pinned by a golden fixture.
func ParseBatchResponse(data []byte) ([]Result, error) {
	r := csv.NewReader(bytes.NewReader(data))
	r.FieldsPerRecord = -1
	var out []Result
	for {
		rec, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		if len(rec) < 3 {
			continue
		}
		res := Result{ID: rec[0], Status: strings.ToLower(rec[2])}
		if res.Status == "match" && len(rec) >= 6 {
			res.Exact = strings.EqualFold(rec[3], "Exact")
			res.Matched = rec[4]
			parts := strings.Split(rec[5], ",")
			if len(parts) == 2 {
				lon, err1 := strconv.ParseFloat(strings.TrimSpace(parts[0]), 64)
				lat, err2 := strconv.ParseFloat(strings.TrimSpace(parts[1]), 64)
				if err1 == nil && err2 == nil {
					res.Lon, res.Lat = lon, lat
				} else {
					res.Status = "no_match"
				}
			}
		}
		out = append(out, res)
	}
	return out, nil
}

// Oneline geocodes a single free-form address.
func (c *Client) Oneline(ctx context.Context, address string) (*Result, error) {
	q := url.Values{"address": {address}, "benchmark": {benchmark}, "format": {"json"}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, onelineURL+"?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("census oneline: %s", resp.Status)
	}
	var payload struct {
		Result struct {
			AddressMatches []struct {
				MatchedAddress string `json:"matchedAddress"`
				Coordinates    struct {
					X float64 `json:"x"`
					Y float64 `json:"y"`
				} `json:"coordinates"`
			} `json:"addressMatches"`
		} `json:"result"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return nil, err
	}
	if len(payload.Result.AddressMatches) == 0 {
		return &Result{Status: "no_match"}, nil
	}
	m := payload.Result.AddressMatches[0]
	return &Result{Status: "match", Matched: m.MatchedAddress, Lon: m.Coordinates.X, Lat: m.Coordinates.Y, Exact: true}, nil
}

// HaversineKm returns the great-circle distance between two points.
func HaversineKm(lat1, lon1, lat2, lon2 float64) float64 {
	const r = 6371.0
	rad := func(d float64) float64 { return d * math.Pi / 180 }
	dLat, dLon := rad(lat2-lat1), rad(lon2-lon1)
	a := math.Sin(dLat/2)*math.Sin(dLat/2) +
		math.Cos(rad(lat1))*math.Cos(rad(lat2))*math.Sin(dLon/2)*math.Sin(dLon/2)
	return 2 * r * math.Asin(math.Sqrt(a))
}

// BoxAround returns a bounding box of radiusKm around a point, for the
// R*Tree prefilter. Longitude degrees shrink with latitude.
func BoxAround(lat, lon, radiusKm float64) (minLat, maxLat, minLon, maxLon float64) {
	dLat := radiusKm / 110.574
	dLon := radiusKm / (111.320 * math.Cos(lat*math.Pi/180))
	return lat - dLat, lat + dLat, lon - dLon, lon + dLon
}
