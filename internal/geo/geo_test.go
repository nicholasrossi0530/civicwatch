package geo

import (
	"math"
	"testing"
)

// Golden fixture in the Census batch response format (quoted CSV, the
// "lon,lat" pair as one field). Shapes taken from the documented API.
const batchFixture = `"1","105 E EGGLESTON ST, Manor, TX, ","Match","Exact","105 E EGGLESTON ST, MANOR, TX, 78653","-97.556742,30.340843","63946351","L"
"2","1 NOWHERE RD, Manor, TX, ","No_Match"
"3","204 SMITH LN, Manor, TX, ","Match","Non_Exact","204 SMITH LN, MANOR, TX, 78653","-97.520000,30.350000","63946000","R"
"4","AMBIGUOUS ST, Manor, TX, ","Tie"
`

func TestParseBatchResponse(t *testing.T) {
	got, err := ParseBatchResponse([]byte(batchFixture))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 4 {
		t.Fatalf("got %d results, want 4: %+v", len(got), got)
	}
	if got[0].Status != "match" || !got[0].Exact || got[0].Lat != 30.340843 || got[0].Lon != -97.556742 {
		t.Errorf("exact match: %+v", got[0])
	}
	if got[1].Status != "no_match" {
		t.Errorf("no match: %+v", got[1])
	}
	if got[2].Status != "match" || got[2].Exact {
		t.Errorf("non-exact: %+v", got[2])
	}
	if got[3].Status != "tie" {
		t.Errorf("tie: %+v", got[3])
	}
}

func TestHaversine(t *testing.T) {
	// Manor City Hall to the Texas Capitol is roughly 19-20 km.
	d := HaversineKm(30.3408, -97.5567, 30.2747, -97.7404)
	if d < 18 || d > 21 {
		t.Fatalf("Manor to Capitol = %.1f km, want roughly 19-20", d)
	}
	if HaversineKm(30, -97, 30, -97) != 0 {
		t.Fatal("zero distance expected")
	}
}

func TestBoxAround(t *testing.T) {
	minLat, maxLat, minLon, maxLon := BoxAround(30.34, -97.55, 1.0)
	if maxLat <= minLat || maxLon <= minLon {
		t.Fatal("degenerate box")
	}
	// The box must contain a point 0.9 km due north.
	lat2 := 30.34 + 0.9/110.574
	if lat2 > maxLat {
		t.Fatalf("box too small: %f > %f", lat2, maxLat)
	}
	if math.Abs((maxLat-minLat)-(2*1.0/110.574)) > 1e-9 {
		t.Fatal("latitude span wrong")
	}
}
