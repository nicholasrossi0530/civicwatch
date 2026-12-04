package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/nicholasrossi0530/civicwatch/internal/geo"
	"github.com/nicholasrossi0530/civicwatch/internal/store"
)

// cmdGeocode resolves every extracted address to coordinates via the Census
// batch geocoder, caching results so an address is never re-geocoded.
// Failures are counted and reported, never silently dropped.
func cmdGeocode(args []string) error {
	fs := flag.NewFlagSet("geocode", flag.ExitOnError)
	city, configPath := cityFlags(fs)
	fs.Parse(args)

	a, err := newAppFor(*city, *configPath)
	if err != nil {
		return err
	}
	defer a.st.Close()
	ctx := context.Background()

	pending, err := a.st.GeoPending()
	if err != nil {
		return err
	}
	var parcels int
	a.st.DB.QueryRow(`SELECT count(DISTINCT norm) FROM entities WHERE kind='parcel'`).Scan(&parcels)
	if len(pending) == 0 {
		fmt.Println("no new addresses to geocode")
		if parcels > 0 {
			fmt.Printf("%d parcel ids remain ungeocoded (county GIS lookup not implemented)\n", parcels)
		}
		return nil
	}
	fmt.Printf("geocoding %d new addresses via the Census batch geocoder\n", len(pending))

	client := geo.New()
	counts := map[string]int{}
	const chunkSize = 5000
	for start := 0; start < len(pending); start += chunkSize {
		end := start + chunkSize
		if end > len(pending) {
			end = len(pending)
		}
		chunk := pending[start:end]
		rows := make([]geo.Row, len(chunk))
		byID := map[string]store.PendingAddress{}
		for i, p := range chunk {
			id := strconv.Itoa(i)
			rows[i] = geo.Row{ID: id, Street: p.Value, City: a.cfg.Name, State: "TX"}
			byID[id] = p
		}
		results, err := client.Batch(ctx, rows)
		if err != nil {
			return fmt.Errorf("census batch: %w", err)
		}
		var save []store.GeoRow
		seen := map[string]bool{}
		for _, r := range results {
			p, ok := byID[r.ID]
			if !ok {
				continue
			}
			seen[r.ID] = true
			counts[r.Status]++
			save = append(save, store.GeoRow{
				Norm: p.Norm, Query: p.Value, Status: r.Status,
				Matched: r.Matched, Lat: r.Lat, Lon: r.Lon, Exact: r.Exact,
			})
		}
		// Rows the geocoder returned nothing for still get a cache entry.
		for id, p := range byID {
			if !seen[id] {
				counts["missing_from_response"]++
				save = append(save, store.GeoRow{Norm: p.Norm, Query: p.Value, Status: "no_match"})
			}
		}
		if err := a.st.SaveGeo(save); err != nil {
			return err
		}
		fmt.Printf("  %d of %d done\n", end, len(pending))
	}
	var keys []string
	for k := range counts {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		fmt.Printf("%-22s %d\n", k, counts[k])
	}
	if parcels > 0 {
		fmt.Printf("%-22s %d (county GIS lookup not implemented)\n", "parcels_unresolved", parcels)
	}
	return nil
}

func parseRadiusKm(s string) (float64, error) {
	s = strings.TrimSpace(strings.ToLower(s))
	unit, factor := "", 1.0
	switch {
	case strings.HasSuffix(s, "mi"):
		unit, factor = "mi", 1.609344
	case strings.HasSuffix(s, "km"):
		unit, factor = "km", 1.0
	case strings.HasSuffix(s, "m"):
		unit, factor = "m", 0.001
	}
	v, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(s, unit)), 64)
	if err != nil || v <= 0 {
		return 0, fmt.Errorf("bad radius %q (use 0.5mi, 800m, 1km)", s)
	}
	return v * factor, nil
}

// cmdNear answers "what is happening near this address", newest first.
func cmdNear(args []string) error {
	fs := flag.NewFlagSet("near", flag.ExitOnError)
	city, configPath := cityFlags(fs)
	radiusFlag := fs.String("radius", "0.5mi", "search radius (0.5mi, 800m, 1km)")
	limit := fs.Int("n", 25, "max results")
	fs.Parse(args)
	if fs.NArg() == 0 {
		return fmt.Errorf("usage: civicwatch near [-city slug] [-radius 0.5mi] \"<address or subdivision>\"")
	}
	query := strings.Join(fs.Args(), " ")
	radiusKm, err := parseRadiusKm(*radiusFlag)
	if err != nil {
		return err
	}
	a, err := newAppFor(*city, *configPath)
	if err != nil {
		return err
	}
	defer a.st.Close()
	ctx := context.Background()

	lat, lon, how, err := a.resolvePoint(ctx, query)
	if err != nil {
		return err
	}
	fmt.Printf("center: %.5f, %.5f (%s), radius %.2f km\n\n", lat, lon, how, radiusKm)

	minLat, maxLat, minLon, maxLon := geo.BoxAround(lat, lon, radiusKm)
	cands, err := a.st.GeoCandidates(minLat, maxLat, minLon, maxLon)
	if err != nil {
		return err
	}
	type hit struct {
		g    store.GeoRow
		dist float64
	}
	var hits []hit
	for _, g := range cands {
		d := geo.HaversineKm(lat, lon, g.Lat, g.Lon)
		if d <= radiusKm {
			hits = append(hits, hit{g, d})
		}
	}
	if len(hits) == 0 {
		fmt.Println("nothing geocoded within that radius (run geocode first, or widen -radius)")
		return nil
	}

	// Every meeting mentioning a nearby address, newest first.
	type row struct {
		date    time.Time
		title   string
		address string
		dist    float64
		snippet string
		outcome string
	}
	// The store holds one SQLite connection, so collect the meeting list
	// fully before running the per-meeting item and decision lookups.
	type meetingHit struct {
		mid, title string
		date       time.Time
		g          store.GeoRow
		dist       float64
	}
	var mhits []meetingHit
	for _, h := range hits {
		mrows, err := a.st.DB.Query(`SELECT DISTINCT m.id, m.title, m.start FROM entities e
			JOIN meetings m ON m.id = e.meeting_id
			WHERE e.kind = 'address' AND e.norm = ?`, h.g.Norm)
		if err != nil {
			return err
		}
		for mrows.Next() {
			var mid, title, start string
			if err := mrows.Scan(&mid, &title, &start); err != nil {
				mrows.Close()
				return err
			}
			t, _ := time.Parse(time.RFC3339, start)
			mhits = append(mhits, meetingHit{mid: mid, title: title, date: t, g: h.g, dist: h.dist})
		}
		mrows.Close()
	}
	var out []row
	for _, mh := range mhits {
		r := row{date: mh.date, title: mh.title, address: mh.g.Matched, dist: mh.dist}
		// The first agenda item mentioning the street gives the context;
		// its decision, when recorded, gives the outcome.
		street := streetPart(mh.g.Query)
		var pos int
		var itemText string
		err := a.st.DB.QueryRow(`SELECT CAST(position AS INTEGER), text FROM items_fts
			WHERE meeting_id = ? AND kind = 'item' AND text LIKE ? LIMIT 1`,
			mh.mid, "%"+street+"%").Scan(&pos, &itemText)
		if err == nil {
			r.snippet = truncate(itemText, 160)
			var disp string
			var vf, va any
			if a.st.DB.QueryRow(`SELECT disposition, vote_for, vote_against FROM decisions
				WHERE meeting_id = ? AND item_position = ?`, mh.mid, pos).Scan(&disp, &vf, &va) == nil {
				r.outcome = disp
				if vfi, ok := vf.(int64); ok {
					r.outcome = fmt.Sprintf("%s %d-%d", disp, vfi, va.(int64))
				}
			}
		}
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].date.After(out[j].date) })
	if len(out) > *limit {
		out = out[:*limit]
	}
	for _, r := range out {
		line := fmt.Sprintf("%s  %.2fkm  %s | %s", r.date.Format("2006-01-02"), r.dist, r.address, r.title)
		if r.outcome != "" {
			line += " [" + r.outcome + "]"
		}
		fmt.Println(line)
		if r.snippet != "" {
			fmt.Printf("    %s\n", r.snippet)
		}
	}
	return nil
}

// streetPart strips the leading house number so item-text matching finds
// "108 W Boyce" via "W Boyce".
func streetPart(addr string) string {
	f := strings.Fields(addr)
	if len(f) > 1 {
		if _, err := strconv.Atoi(f[0]); err == nil {
			return strings.Join(f[1:], " ")
		}
	}
	return addr
}

// resolvePoint turns a query into coordinates: a street address via the
// Census geocoder, else a project/subdivision name via the centroid of its
// meetings' geocoded addresses.
func (a *app) resolvePoint(ctx context.Context, query string) (lat, lon float64, how string, err error) {
	if strings.IndexFunc(query, func(r rune) bool { return r >= '0' && r <= '9' }) >= 0 {
		res, err := geo.New().Oneline(ctx, fmt.Sprintf("%s, %s, TX", query, a.cfg.Name))
		if err != nil {
			return 0, 0, "", err
		}
		if res.Status == "match" {
			return res.Lat, res.Lon, "address: " + res.Matched, nil
		}
	}
	// Subdivision centroid: geocoded addresses of meetings naming the project.
	rows, err := a.st.DB.Query(`SELECT g.lat, g.lon FROM geo g
		WHERE g.status = 'match' AND g.norm IN (
			SELECT DISTINCT e2.norm FROM entities e2
			WHERE e2.kind = 'address' AND e2.meeting_id IN (
				SELECT e1.meeting_id FROM entities e1
				WHERE e1.kind = 'project' AND e1.norm LIKE ?))`,
		"%"+strings.ToLower(query)+"%")
	if err != nil {
		return 0, 0, "", err
	}
	defer rows.Close()
	n := 0
	for rows.Next() {
		var la, lo float64
		if err := rows.Scan(&la, &lo); err != nil {
			return 0, 0, "", err
		}
		lat += la
		lon += lo
		n++
	}
	if n == 0 {
		return 0, 0, "", fmt.Errorf("could not resolve %q as an address or a known project name", query)
	}
	return lat / float64(n), lon / float64(n), fmt.Sprintf("centroid of %d addresses tied to %q", n, query), nil
}

// cmdGeoJSON exports every geocoded address as a GeoJSON FeatureCollection.
func cmdGeoJSON(args []string) error {
	fs := flag.NewFlagSet("geojson", flag.ExitOnError)
	city, configPath := cityFlags(fs)
	outPath := fs.String("o", "", "output file (default reports/<city>/map.geojson)")
	fs.Parse(args)

	a, err := newAppFor(*city, *configPath)
	if err != nil {
		return err
	}
	defer a.st.Close()
	if *outPath == "" {
		*outPath = a.cfg.ReportDir() + "/map.geojson"
	}
	fc, err := a.buildGeoJSON()
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(fc, "", " ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dirOf(*outPath), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(*outPath, data, 0o644); err != nil {
		return err
	}
	fmt.Printf("%d features written to %s\n", len(fc.Features), *outPath)
	return nil
}

type geoJSON struct {
	Type     string       `json:"type"`
	Features []geoFeature `json:"features"`
}

type geoFeature struct {
	Type       string         `json:"type"`
	Geometry   map[string]any `json:"geometry"`
	Properties map[string]any `json:"properties"`
}

func (a *app) buildGeoJSON() (*geoJSON, error) {
	matched, err := a.st.GeoMatchedAll()
	if err != nil {
		return nil, err
	}
	fc := &geoJSON{Type: "FeatureCollection", Features: []geoFeature{}}
	for _, g := range matched {
		var mentions int
		var last, sample string
		a.st.DB.QueryRow(`SELECT count(DISTINCT meeting_id), max(substr(m.start,1,10)) FROM entities e
			JOIN meetings m ON m.id = e.meeting_id
			WHERE e.kind='address' AND e.norm = ?`, g.Norm).Scan(&mentions, &last)
		a.st.DB.QueryRow(`SELECT text FROM items_fts WHERE kind='item' AND text LIKE ? LIMIT 1`,
			"%"+streetPart(g.Query)+"%").Scan(&sample)
		fc.Features = append(fc.Features, geoFeature{
			Type:     "Feature",
			Geometry: map[string]any{"type": "Point", "coordinates": []float64{g.Lon, g.Lat}},
			Properties: map[string]any{
				"address":  g.Matched,
				"mentions": mentions,
				"last":     last,
				"sample":   publicText(sample, 200),
				"exact":    g.Exact,
			},
		})
	}
	return fc, nil
}
