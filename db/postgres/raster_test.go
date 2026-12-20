package postgres

import (
	"encoding/binary"
	"math"
	"testing"
)

func TestRasterWKBEncodeDecode(t *testing.T) {
	raster, err := NewRaster(2, 2, 4326, RasterBand{
		PixelType: RasterPixel8BUI,
		NoData:    NoDataValue(255),
		Values:    []float64{1, 2, 3, 4},
	})
	if err != nil {
		t.Fatal(err)
	}
	raster.ScaleX, raster.ScaleY = 10, -10
	raster.IPX, raster.IPY = 500000, 4500000
	raster.SkewX, raster.SkewY = 1, 2
	encoded, err := raster.EncodeWKB()
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := ParseRasterWKB(encoded)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.SRID != 4326 || parsed.Width != 2 || parsed.Height != 2 ||
		parsed.ScaleX != 10 || parsed.ScaleY != -10 || parsed.SkewX != 1 || parsed.SkewY != 2 {
		t.Fatalf("parsed raster = %+v", parsed)
	}
	if len(parsed.Bands) != 1 || parsed.Bands[0].PixelType != RasterPixel8BUI ||
		parsed.Bands[0].NoData == nil || *parsed.Bands[0].NoData != 255 {
		t.Fatalf("parsed bands = %+v", parsed.Bands)
	}
	for y := 0; y < 2; y++ {
		for x := 0; x < 2; x++ {
			value, err := parsed.At(0, x, y)
			if err != nil {
				t.Fatal(err)
			}
			want := float64(y*2 + x + 1)
			if value != want {
				t.Fatalf("pixel (%d,%d) = %g, want %g", x, y, value, want)
			}
		}
	}
	if err := parsed.SetValue(0, 1, 0, 9); err != nil {
		t.Fatal(err)
	}
	if value, _ := parsed.At(0, 1, 0); value != 9 {
		t.Fatalf("SetValue did not apply: %g", value)
	}
	if _, err := parsed.At(1, 0, 0); err == nil {
		t.Fatal("band index out of range accepted")
	}
	if _, err := parsed.At(0, 2, 0); err == nil {
		t.Fatal("pixel index out of range accepted")
	}
	if err := parsed.SetValue(0, -1, 0, 1); err == nil {
		t.Fatal("negative pixel accepted")
	}
	if err := parsed.SetValue(0, 0, 0, 1); err != nil {
		t.Fatal(err)
	}
	text, err := parsed.HexWKB()
	if err != nil {
		t.Fatal(err)
	}
	hexParsed, err := ParseRasterHex(text)
	if err != nil || hexParsed.SRID != 4326 {
		t.Fatalf("hex parse = %+v, %v", hexParsed, err)
	}
	if parsed.String() != text {
		t.Fatal("String does not return HEXWKB")
	}
	marshaled, err := parsed.MarshalText()
	if err != nil || string(marshaled) != text {
		t.Fatalf("MarshalText = %q, %v", marshaled, err)
	}
	var scanned Raster
	if err := scanned.SetDatabaseValue(text); err != nil {
		t.Fatal(err)
	}
	if scanned.Width != 2 || scanned.Height != 2 {
		t.Fatalf("scanned raster = %+v", scanned)
	}
	if err := scanned.SetDatabaseValue(encoded); err != nil {
		t.Fatal(err)
	}
	if err := scanned.SetDatabaseValue(nil); err != nil || len(scanned.Bands) != 0 {
		t.Fatalf("nil scan = %+v, %v", scanned, err)
	}
	if err := scanned.SetDatabaseValue(42); err == nil {
		t.Fatal("invalid raster scan type accepted")
	}
}

func TestRasterPixelTypesAndStatistics(t *testing.T) {
	cases := []struct {
		name  string
		kind  RasterPixelType
		value float64
		want  float64
	}{
		{"1BB", RasterPixel1BB, 1, 1},
		{"2BUI", RasterPixel2BUI, 3, 3},
		{"4BUI", RasterPixel4BUI, 15, 15},
		{"8BSI", RasterPixel8BSI, -120, -120},
		{"8BUI", RasterPixel8BUI, 250, 250},
		{"16BSI", RasterPixel16BSI, -30000, -30000},
		{"16BUI", RasterPixel16BUI, 60000, 60000},
		{"16BF", RasterPixel16BF, 1.5, 1.5},
		{"32BSI", RasterPixel32BSI, -1000000, -1000000},
		{"32BUI", RasterPixel32BUI, 4000000000, 4000000000},
		{"32BF", RasterPixel32BF, 3.25, 3.25},
		{"64BF", RasterPixel64BF, math.Pi, math.Pi},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			raster, err := NewRaster(1, 1, 3857, RasterBand{
				PixelType: testCase.kind,
				Values:    []float64{testCase.value},
			})
			if err != nil {
				t.Fatal(err)
			}
			encoded, err := raster.EncodeWKB()
			if err != nil {
				t.Fatal(err)
			}
			parsed, err := ParseRasterWKB(encoded)
			if err != nil {
				t.Fatal(err)
			}
			got, err := parsed.At(0, 0, 0)
			if err != nil {
				t.Fatal(err)
			}
			if math.Abs(got-testCase.want) > 1e-6 {
				t.Fatalf("%s roundtrip = %g, want %g", testCase.name, got, testCase.want)
			}
		})
	}
	// Out-of-range integer pixels are rejected during encoding.
	bad, _ := NewRaster(1, 1, 0, RasterBand{PixelType: RasterPixel8BUI, Values: []float64{300}})
	if _, err := bad.EncodeWKB(); err == nil {
		t.Fatal("out-of-range 8BUI pixel accepted")
	}
	if err := bad.SetValue(0, 0, 0, 1); err != nil {
		t.Fatal(err)
	}
	// Statistics skip nodata values.
	raster, err := NewRaster(2, 1, 4326, RasterBand{
		PixelType: RasterPixel32BF,
		NoData:    NoDataValue(-9999),
		Values:    []float64{2, -9999},
	})
	if err != nil {
		t.Fatal(err)
	}
	// Add a second valid value to exercise min/max/mean.
	raster.Bands[0].Values = []float64{2, 4}
	raster.Bands[0].NoData = nil
	stats, err := raster.Statistics(0)
	if err != nil {
		t.Fatal(err)
	}
	if stats.Count != 2 || stats.Min != 2 || stats.Max != 4 || stats.Mean != 3 || stats.Sum != 6 {
		t.Fatalf("statistics = %+v", stats)
	}
	if _, err := raster.Statistics(1); err == nil {
		t.Fatal("statistics band out of range accepted")
	}
	// Nodata handling.
	raster.Bands[0].NoData = NoDataValue(4)
	stats, _ = raster.Statistics(0)
	if stats.Count != 1 || stats.NoData != 1 || stats.Mean != 2 {
		t.Fatalf("nodata statistics = %+v", stats)
	}
	if !raster.IsNoData(0, 1, 0) || raster.IsNoData(0, 0, 0) {
		t.Fatal("IsNoData is wrong")
	}
	raster.Bands[0].Values[0] = 1.5
	raster.ScaleX, raster.ScaleY = 2, -3
	raster.IPX, raster.IPY = 10, 20
	x, y := raster.PixelToWorld(1, 2)
	if x != 12 || y != 14 {
		t.Fatalf("PixelToWorld = %g,%g", x, y)
	}
	minX, minY, maxX, maxY, ok := raster.Bounds()
	if !ok || minX != 10 || maxX != 14 || minY != 17 || maxY != 20 {
		t.Fatalf("Bounds = %g,%g,%g,%g %v", minX, minY, maxX, maxY, ok)
	}
	if _, _, _, _, ok := (Raster{}).Bounds(); ok {
		t.Fatal("empty raster has bounds")
	}
}

func TestRasterDecodeBigEndianAndErrors(t *testing.T) {
	// Build a minimal big-endian 1x1 8BUI raster manually.
	header := make([]byte, 0, 64)
	header = append(header, 0) // big endian
	var raw [8]byte
	binary.BigEndian.PutUint16(raw[:2], 0)
	header = append(header, raw[:2]...)
	binary.BigEndian.PutUint16(raw[:2], 1)
	header = append(header, raw[:2]...)
	for i := 0; i < 6; i++ {
		binary.BigEndian.PutUint64(raw[:], math.Float64bits(1))
		header = append(header, raw[:]...)
	}
	binary.BigEndian.PutUint32(raw[:4], 4326)
	header = append(header, raw[:4]...)
	binary.BigEndian.PutUint16(raw[:2], 1)
	header = append(header, raw[:2]...)
	binary.BigEndian.PutUint16(raw[:2], 1)
	header = append(header, raw[:2]...)
	header = append(header, byte(RasterPixel8BUI)) // no nodata
	header = append(header, 0, 7)                  // nodata placeholder + one pixel
	parsed, err := ParseRasterWKB(header)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.SRID != 4326 || parsed.Width != 1 || parsed.Height != 1 {
		t.Fatalf("big-endian raster = %+v", parsed)
	}
	if value, _ := parsed.At(0, 0, 0); value != 7 {
		t.Fatalf("big-endian pixel = %g", value)
	}

	if _, err := NewRaster(1, 1, 0, RasterBand{PixelType: RasterPixel8BUI, Values: []float64{1, 2}}); err == nil {
		t.Fatal("wrong band value count accepted")
	}
	if _, err := NewRaster(0, 1, 0); err == nil {
		t.Fatal("zero width accepted")
	}
	if _, err := NewRaster(1, 1, 0, RasterBand{PixelType: RasterPixelType(99)}); err == nil {
		t.Fatal("unsupported pixel type accepted")
	}
	if _, err := ParseRasterWKB([]byte{1, 2}); err == nil {
		t.Fatal("short raster accepted")
	}
	if _, err := ParseRasterWKB(append([]byte{2}, header[1:]...)); err == nil {
		t.Fatal("invalid endian accepted")
	}
	badVersion := append([]byte{}, header...)
	binary.BigEndian.PutUint16(badVersion[2:4], 3)
	if _, err := ParseRasterWKB(badVersion); err == nil {
		t.Fatal("unsupported version accepted")
	}
	// Out-of-database band flag is rejected.
	outDB := append([]byte{}, header...)
	outDB[61] |= 0x80
	if _, err := ParseRasterWKB(outDB); err == nil {
		t.Fatal("out-db band accepted")
	}
	if _, err := ParseRasterWKB(header[:len(header)-1]); err == nil {
		t.Fatal("truncated raster accepted")
	}
	if _, err := ParseRasterWKB(append(append([]byte{}, header...), 0)); err == nil {
		t.Fatal("trailing raster bytes accepted")
	}
	if _, err := ParseRasterHex(""); err == nil {
		t.Fatal("empty raster hex accepted")
	}
	if _, err := ParseRasterHex("zz"); err == nil {
		t.Fatal("invalid raster hex accepted")
	}
	var nilRaster *Raster
	if err := nilRaster.SetDatabaseValue(""); err == nil {
		t.Fatal("nil raster destination accepted")
	}
	encoded, _ := (&Raster{}).EncodeWKB()
	_ = encoded
}
