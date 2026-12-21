package postgres

import (
	"encoding/binary"
	"math"
	"testing"
)

func TestGeometryMySQLDatabaseFormat(t *testing.T) {
	// MySQL internal geometry: 4-byte little-endian SRID + little-endian WKB.
	raw := make([]byte, 4+1+4+16)
	binary.LittleEndian.PutUint32(raw[0:4], 4326)
	raw[4] = 1 // little endian WKB
	binary.LittleEndian.PutUint32(raw[5:9], 1)
	binary.LittleEndian.PutUint64(raw[9:17], math.Float64bits(1.5))
	binary.LittleEndian.PutUint64(raw[17:25], math.Float64bits(2.5))
	var geometry Geometry
	if err := geometry.SetDatabaseValue(raw); err != nil {
		t.Fatal(err)
	}
	if geometry.Kind != "Point" || geometry.SRID != 4326 || geometry.Points[0][0].X != 1.5 || geometry.Points[0][0].Y != 2.5 {
		t.Fatalf("MySQL geometry = %+v", geometry)
	}
	wkt, srid := geometry.SQLGeometry()
	if wkt != "POINT(1.5 2.5)" || srid != 4326 {
		t.Fatalf("SQLGeometry = %q %d", wkt, srid)
	}
}

func TestRasterMapAlgebraAndResample(t *testing.T) {
	raster, err := NewRaster(2, 2, 4326, RasterBand{
		PixelType: RasterPixel8BUI, NoData: NoDataValue(0), Values: []float64{1, 2, 3, 0},
	})
	if err != nil {
		t.Fatal(err)
	}
	mapped, err := raster.MapBand(0, func(v float64) float64 { return v * 10 })
	if err != nil {
		t.Fatal(err)
	}
	if mapped.Bands[0].Values[0] != 10 || mapped.Bands[0].Values[3] != 0 || mapped.Bands[0].NoData == nil || *mapped.Bands[0].NoData != 0 {
		t.Fatalf("mapped band = %+v", mapped.Bands[0])
	}
	if raster.Bands[0].Values[0] != 1 {
		t.Fatal("MapBand mutated receiver")
	}
	resampled, err := raster.Resample(4, 4)
	if err != nil {
		t.Fatal(err)
	}
	if resampled.Width != 4 || resampled.Height != 4 || resampled.Bands[0].Values[0] != 1 || resampled.Bands[0].Values[15] != 0 {
		t.Fatalf("resampled = %+v", resampled.Bands[0])
	}
	other, _ := NewRaster(2, 2, 4326, RasterBand{PixelType: RasterPixel8BUI, Values: []float64{2, 3, 4, 5}})
	overlaid, err := raster.OverlayBands(other, 0, 0, func(a, b float64) float64 { return a + b })
	if err != nil {
		t.Fatal(err)
	}
	if overlaid.Bands[0].Values[0] != 3 || overlaid.Bands[0].Values[2] != 7 {
		t.Fatalf("overlay = %+v", overlaid.Bands[0])
	}
	if _, err := raster.OverlayBands(other, 1, 0, nil); err == nil {
		t.Fatal("invalid overlay band accepted")
	}
}
