package postgres

import (
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"math"
	"strings"
)

// RasterPixelType identifies the pixel storage type of a PostGIS raster band.
type RasterPixelType uint8

// PostGIS raster pixel types, matching librtcore's rt_pixtype values.
const (
	RasterPixel1BB   RasterPixelType = 0
	RasterPixel2BUI  RasterPixelType = 1
	RasterPixel4BUI  RasterPixelType = 2
	RasterPixel8BSI  RasterPixelType = 3
	RasterPixel8BUI  RasterPixelType = 4
	RasterPixel16BSI RasterPixelType = 5
	RasterPixel16BUI RasterPixelType = 6
	RasterPixel32BSI RasterPixelType = 7
	RasterPixel32BUI RasterPixelType = 8
	RasterPixel32BF  RasterPixelType = 9
	RasterPixel64BF  RasterPixelType = 10
	RasterPixel16BF  RasterPixelType = 11
)

// RasterPixelSize returns the encoded byte size of one pixel.
func (t RasterPixelType) PixelSize() int {
	switch t {
	case RasterPixel1BB, RasterPixel2BUI, RasterPixel4BUI, RasterPixel8BSI, RasterPixel8BUI:
		return 1
	case RasterPixel16BSI, RasterPixel16BUI, RasterPixel16BF:
		return 2
	case RasterPixel32BSI, RasterPixel32BUI, RasterPixel32BF:
		return 4
	case RasterPixel64BF:
		return 8
	default:
		return 0
	}
}

// String returns the PostGIS pixel type name.
func (t RasterPixelType) String() string {
	switch t {
	case RasterPixel1BB:
		return "1BB"
	case RasterPixel2BUI:
		return "2BUI"
	case RasterPixel4BUI:
		return "4BUI"
	case RasterPixel8BSI:
		return "8BSI"
	case RasterPixel8BUI:
		return "8BUI"
	case RasterPixel16BSI:
		return "16BSI"
	case RasterPixel16BUI:
		return "16BUI"
	case RasterPixel32BSI:
		return "32BSI"
	case RasterPixel32BUI:
		return "32BUI"
	case RasterPixel32BF:
		return "32BF"
	case RasterPixel64BF:
		return "64BF"
	case RasterPixel16BF:
		return "16BF"
	default:
		return fmt.Sprintf("pixelType(%d)", uint8(t))
	}
}

// RasterBand is one band of a PostGIS raster.
type RasterBand struct {
	PixelType RasterPixelType
	// NoData is nil when the band has no nodata value.
	NoData *float64
	// Values are row-major pixels from upper-left to lower-right.
	Values []float64
}

// NoDataValue returns a pointer suitable for RasterBand.NoData.
func NoDataValue(value float64) *float64 {
	copied := value
	return &copied
}

// Raster is a PostGIS raster value with its geotransform, SRID and bands.
// It encodes to the standard PostGIS raster HEXWKB representation.
type Raster struct {
	SRID   int32
	Width  int
	Height int
	ScaleX float64
	ScaleY float64
	IPX    float64
	IPY    float64
	SkewX  float64
	SkewY  float64
	Bands  []RasterBand
}

// RasterStatistics summarises the valid pixels of one band.
type RasterStatistics struct {
	Count  int
	NoData int
	Min    float64
	Max    float64
	Mean   float64
	Sum    float64
}

// NewRaster builds an in-database raster with a default geotransform
// (ScaleX=1, ScaleY=-1, upper-left IPX=0, IPY=height).
func NewRaster(width, height int, srid int32, bands ...RasterBand) (Raster, error) {
	if width <= 0 || height <= 0 || width > 65535 || height > 65535 {
		return Raster{}, fmt.Errorf("postgres: raster dimensions %dx%d are out of range", width, height)
	}
	raster := Raster{
		SRID: srid, Width: width, Height: height,
		ScaleX: 1, ScaleY: -1, IPX: 0, IPY: float64(height),
		Bands: make([]RasterBand, 0, len(bands)),
	}
	for index, band := range bands {
		if band.PixelType.PixelSize() == 0 {
			return Raster{}, fmt.Errorf("postgres: raster band %d has unsupported pixel type %d", index, band.PixelType)
		}
		values := make([]float64, width*height)
		if band.Values != nil {
			if len(band.Values) != width*height {
				return Raster{}, fmt.Errorf("postgres: raster band %d has %d values, want %d", index, len(band.Values), width*height)
			}
			copy(values, band.Values)
		}
		copied := band
		copied.Values = values
		if band.NoData != nil {
			copied.NoData = NoDataValue(*band.NoData)
		}
		raster.Bands = append(raster.Bands, copied)
	}
	return raster, nil
}

// EncodeWKB serialises the raster in PostGIS WKB format.
func (r Raster) EncodeWKB() ([]byte, error) {
	if r.Width <= 0 || r.Height <= 0 || r.Width > 65535 || r.Height > 65535 {
		return nil, fmt.Errorf("postgres: raster dimensions %dx%d are out of range", r.Width, r.Height)
	}
	if len(r.Bands) > 65535 {
		return nil, fmt.Errorf("postgres: raster has too many bands")
	}
	size := 61
	for index, band := range r.Bands {
		pixelSize := band.PixelType.PixelSize()
		if pixelSize == 0 {
			return nil, fmt.Errorf("postgres: raster band %d has unsupported pixel type %d", index, band.PixelType)
		}
		if len(band.Values) != r.Width*r.Height {
			return nil, fmt.Errorf("postgres: raster band %d has %d values, want %d", index, len(band.Values), r.Width*r.Height)
		}
		size += 1 + pixelSize + pixelSize*r.Width*r.Height
	}
	out := make([]byte, 0, size)
	out = append(out, 1) // little endian
	out = appendU16(out, 0, 0)
	out = appendU16(out, 0, uint16(len(r.Bands)))
	for _, value := range []float64{r.ScaleX, r.ScaleY, r.IPX, r.IPY, r.SkewX, r.SkewY} {
		out = appendU64(out, 0, math.Float64bits(value))
	}
	out = appendU32(out, 0, uint32(r.SRID))
	out = appendU16(out, 0, uint16(r.Width))
	out = appendU16(out, 0, uint16(r.Height))
	for index, band := range r.Bands {
		flags := byte(band.PixelType)
		if band.NoData != nil {
			flags |= 0x40
		}
		out = append(out, flags)
		noData := 0.0
		if band.NoData != nil {
			noData = *band.NoData
		}
		encoded, err := encodeRasterPixel(noData, band.PixelType, 1)
		if err != nil {
			return nil, fmt.Errorf("postgres: raster band %d nodata: %w", index, err)
		}
		out = append(out, encoded...)
		for pixelIndex, value := range band.Values {
			encoded, err := encodeRasterPixel(value, band.PixelType, 1)
			if err != nil {
				return nil, fmt.Errorf("postgres: raster band %d pixel %d: %w", index, pixelIndex, err)
			}
			out = append(out, encoded...)
		}
	}
	return out, nil
}

// ParseRasterWKB decodes a PostGIS raster WKB payload.
func ParseRasterWKB(data []byte) (Raster, error) {
	if len(data) < 61 {
		return Raster{}, fmt.Errorf("postgres: raster WKB is too short")
	}
	endian := data[0]
	if endian > 1 {
		return Raster{}, fmt.Errorf("postgres: invalid raster endian marker %d", endian)
	}
	var order binary.ByteOrder = binary.LittleEndian
	if endian == 0 {
		order = binary.BigEndian
	}
	offset := 1
	version := order.Uint16(data[offset:])
	offset += 2
	if version != 0 {
		return Raster{}, fmt.Errorf("postgres: unsupported raster WKB version %d", version)
	}
	bandCount := int(order.Uint16(data[offset:]))
	offset += 2
	scaleX := math.Float64frombits(order.Uint64(data[offset:]))
	offset += 8
	scaleY := math.Float64frombits(order.Uint64(data[offset:]))
	offset += 8
	ipX := math.Float64frombits(order.Uint64(data[offset:]))
	offset += 8
	ipY := math.Float64frombits(order.Uint64(data[offset:]))
	offset += 8
	skewX := math.Float64frombits(order.Uint64(data[offset:]))
	offset += 8
	skewY := math.Float64frombits(order.Uint64(data[offset:]))
	offset += 8
	srid := int32(order.Uint32(data[offset:]))
	offset += 4
	width := int(order.Uint16(data[offset:]))
	offset += 2
	height := int(order.Uint16(data[offset:]))
	offset += 2
	if width == 0 || height == 0 {
		return Raster{}, fmt.Errorf("postgres: raster has empty dimensions")
	}
	raster := Raster{
		SRID: srid, Width: width, Height: height,
		ScaleX: scaleX, ScaleY: scaleY, IPX: ipX, IPY: ipY, SkewX: skewX, SkewY: skewY,
		Bands: make([]RasterBand, 0, bandCount),
	}
	pixelCount := width * height
	for bandIndex := 0; bandIndex < bandCount; bandIndex++ {
		if offset >= len(data) {
			return Raster{}, fmt.Errorf("postgres: truncated raster band %d", bandIndex)
		}
		flags := data[offset]
		offset++
		if flags&0x80 != 0 {
			return Raster{}, fmt.Errorf("postgres: out-of-database raster bands are not supported")
		}
		pixelType := RasterPixelType(flags & 0x3f)
		pixelSize := pixelType.PixelSize()
		if pixelSize == 0 {
			return Raster{}, fmt.Errorf("postgres: unsupported raster pixel type %d", pixelType)
		}
		if offset+pixelSize > len(data) {
			return Raster{}, fmt.Errorf("postgres: truncated raster nodata")
		}
		noDataValue, err := decodeRasterPixel(data[offset:offset+pixelSize], pixelType, endian)
		if err != nil {
			return Raster{}, err
		}
		offset += pixelSize
		dataSize := pixelCount * pixelSize
		if offset+dataSize > len(data) {
			return Raster{}, fmt.Errorf("postgres: truncated raster band data")
		}
		values := make([]float64, pixelCount)
		for i := 0; i < pixelCount; i++ {
			value, err := decodeRasterPixel(data[offset+i*pixelSize:offset+(i+1)*pixelSize], pixelType, endian)
			if err != nil {
				return Raster{}, err
			}
			values[i] = value
		}
		offset += dataSize
		band := RasterBand{PixelType: pixelType, Values: values}
		if flags&0x40 != 0 {
			band.NoData = NoDataValue(noDataValue)
		}
		raster.Bands = append(raster.Bands, band)
	}
	if offset != len(data) {
		return Raster{}, fmt.Errorf("postgres: %d trailing bytes in raster WKB", len(data)-offset)
	}
	return raster, nil
}

// ParseRasterHex parses the HEXWKB text representation returned by PostGIS.
func ParseRasterHex(text string) (Raster, error) {
	text = strings.TrimSpace(text)
	text = strings.TrimPrefix(text, `\x`)
	if text == "" {
		return Raster{}, fmt.Errorf("postgres: empty raster hex")
	}
	data, err := hex.DecodeString(text)
	if err != nil {
		return Raster{}, fmt.Errorf("postgres: invalid raster hex: %w", err)
	}
	return ParseRasterWKB(data)
}

// HexWKB renders the raster as PostGIS HEXWKB text.
func (r Raster) HexWKB() (string, error) {
	data, err := r.EncodeWKB()
	if err != nil {
		return "", err
	}
	return hex.EncodeToString(data), nil
}

// String implements fmt.Stringer using HEXWKB.
func (r Raster) String() string {
	text, err := r.HexWKB()
	if err != nil {
		return ""
	}
	return text
}

// MarshalText implements encoding.TextMarshaler for query parameters.
func (r Raster) MarshalText() ([]byte, error) {
	text, err := r.HexWKB()
	if err != nil {
		return nil, err
	}
	return []byte(text), nil
}

// SetDatabaseValue implements database scanning for raster columns.
func (r *Raster) SetDatabaseValue(src any) error {
	if r == nil {
		return fmt.Errorf("postgres: nil raster destination")
	}
	switch typed := src.(type) {
	case nil:
		*r = Raster{}
		return nil
	case Raster:
		*r = typed
		return nil
	case string:
		parsed, err := ParseRasterHex(typed)
		if err != nil {
			return err
		}
		*r = parsed
		return nil
	case []byte:
		if len(typed) >= 61 && (typed[0] == 0 || typed[0] == 1) {
			if parsed, err := ParseRasterWKB(typed); err == nil {
				*r = parsed
				return nil
			}
		}
		parsed, err := ParseRasterHex(string(typed))
		if err != nil {
			return err
		}
		*r = parsed
		return nil
	default:
		return fmt.Errorf("postgres: cannot scan %T into Raster", src)
	}
}

func decodeRaster(s string) (Raster, error) {
	return ParseRasterHex(s)
}

// At returns the value of a band at column x, row y.
func (r Raster) At(band, x, y int) (float64, error) {
	if band < 0 || band >= len(r.Bands) {
		return 0, fmt.Errorf("postgres: raster band %d out of range", band)
	}
	if x < 0 || y < 0 || x >= r.Width || y >= r.Height {
		return 0, fmt.Errorf("postgres: raster pixel (%d,%d) out of range", x, y)
	}
	return r.Bands[band].Values[y*r.Width+x], nil
}

// SetValue changes one pixel value. The receiver is modified in place and its
// band slice is copied before mutation so sharing the original raster is safe.
func (r *Raster) SetValue(band, x, y int, value float64) error {
	if r == nil {
		return fmt.Errorf("postgres: nil raster")
	}
	if band < 0 || band >= len(r.Bands) {
		return fmt.Errorf("postgres: raster band %d out of range", band)
	}
	if x < 0 || y < 0 || x >= r.Width || y >= r.Height {
		return fmt.Errorf("postgres: raster pixel (%d,%d) out of range", x, y)
	}
	values := make([]float64, len(r.Bands[band].Values))
	copy(values, r.Bands[band].Values)
	values[y*r.Width+x] = value
	r.Bands[band].Values = values
	return nil
}

// IsNoData reports whether a pixel equals the band's nodata value.
func (r Raster) IsNoData(band, x, y int) bool {
	value, err := r.At(band, x, y)
	if err != nil {
		return false
	}
	noData := r.Bands[band].NoData
	return noData != nil && (math.IsNaN(value) && math.IsNaN(*noData) || value == *noData)
}

// Statistics computes min, max, sum, mean and nodata count for one band.
func (r Raster) Statistics(band int) (RasterStatistics, error) {
	if band < 0 || band >= len(r.Bands) {
		return RasterStatistics{}, fmt.Errorf("postgres: raster band %d out of range", band)
	}
	var stats RasterStatistics
	bandData := r.Bands[band]
	for y := 0; y < r.Height; y++ {
		for x := 0; x < r.Width; x++ {
			if r.IsNoData(band, x, y) {
				stats.NoData++
				continue
			}
			value := bandData.Values[y*r.Width+x]
			if stats.Count == 0 {
				stats.Min, stats.Max = value, value
			} else {
				if value < stats.Min {
					stats.Min = value
				}
				if value > stats.Max {
					stats.Max = value
				}
			}
			stats.Count++
			stats.Sum += value
		}
	}
	if stats.Count > 0 {
		stats.Mean = stats.Sum / float64(stats.Count)
	}
	return stats, nil
}

// PixelToWorld maps a pixel coordinate (column, row; fractional values allowed)
// to world coordinates using the raster geotransform.
func (r Raster) PixelToWorld(column, row float64) (float64, float64) {
	x := r.IPX + column*r.ScaleX + row*r.SkewX
	y := r.IPY + column*r.SkewY + row*r.ScaleY
	return x, y
}

// Bounds returns the world-coordinate bounding box of the raster.
func (r Raster) Bounds() (minX, minY, maxX, maxY float64, ok bool) {
	if r.Width <= 0 || r.Height <= 0 {
		return 0, 0, 0, 0, false
	}
	x0, y0 := r.PixelToWorld(0, 0)
	x1, y1 := r.PixelToWorld(float64(r.Width), 0)
	x2, y2 := r.PixelToWorld(0, float64(r.Height))
	x3, y3 := r.PixelToWorld(float64(r.Width), float64(r.Height))
	minX, maxX = math.Min(math.Min(x0, x1), math.Min(x2, x3)), math.Max(math.Max(x0, x1), math.Max(x2, x3))
	minY, maxY = math.Min(math.Min(y0, y1), math.Min(y2, y3)), math.Max(math.Max(y0, y1), math.Max(y2, y3))
	return minX, minY, maxX, maxY, true
}

// ---- WKB pixel codec ----

func appendU16(buffer []byte, _ int, value uint16) []byte {
	var raw [2]byte
	binary.LittleEndian.PutUint16(raw[:], value)
	return append(buffer, raw[:]...)
}

func appendU32(buffer []byte, _ int, value uint32) []byte {
	var raw [4]byte
	binary.LittleEndian.PutUint32(raw[:], value)
	return append(buffer, raw[:]...)
}

func appendU64(buffer []byte, _ int, value uint64) []byte {
	var raw [8]byte
	binary.LittleEndian.PutUint64(raw[:], value)
	return append(buffer, raw[:]...)
}

func encodeRasterPixel(value float64, pixelType RasterPixelType, _ byte) ([]byte, error) {
	integral := math.Trunc(value)
	switch pixelType {
	case RasterPixel1BB:
		if value != 0 && value != 1 {
			return nil, fmt.Errorf("value %g out of range for 1BB", value)
		}
		return []byte{byte(value)}, nil
	case RasterPixel2BUI:
		if value != integral || value < 0 || value > 3 {
			return nil, fmt.Errorf("value %g out of range for 2BUI", value)
		}
		return []byte{byte(value)}, nil
	case RasterPixel4BUI:
		if value != integral || value < 0 || value > 15 {
			return nil, fmt.Errorf("value %g out of range for 4BUI", value)
		}
		return []byte{byte(value)}, nil
	case RasterPixel8BSI:
		if value != integral || value < -128 || value > 127 {
			return nil, fmt.Errorf("value %g out of range for 8BSI", value)
		}
		return []byte{byte(int8(value))}, nil
	case RasterPixel8BUI:
		if value != integral || value < 0 || value > 255 {
			return nil, fmt.Errorf("value %g out of range for 8BUI", value)
		}
		return []byte{byte(value)}, nil
	case RasterPixel16BSI:
		if value != integral || value < -32768 || value > 32767 {
			return nil, fmt.Errorf("value %g out of range for 16BSI", value)
		}
		raw := make([]byte, 2)
		binary.LittleEndian.PutUint16(raw, uint16(int16(value)))
		return raw, nil
	case RasterPixel16BUI:
		if value != integral || value < 0 || value > 65535 {
			return nil, fmt.Errorf("value %g out of range for 16BUI", value)
		}
		raw := make([]byte, 2)
		binary.LittleEndian.PutUint16(raw, uint16(value))
		return raw, nil
	case RasterPixel16BF:
		bits := float32ToFloat16Bits(float32(value))
		raw := make([]byte, 2)
		binary.LittleEndian.PutUint16(raw, bits)
		return raw, nil
	case RasterPixel32BSI:
		if value != integral || value < math.MinInt32 || value > math.MaxInt32 {
			return nil, fmt.Errorf("value %g out of range for 32BSI", value)
		}
		raw := make([]byte, 4)
		binary.LittleEndian.PutUint32(raw, uint32(int32(value)))
		return raw, nil
	case RasterPixel32BUI:
		if value != integral || value < 0 || value > math.MaxUint32 {
			return nil, fmt.Errorf("value %g out of range for 32BUI", value)
		}
		raw := make([]byte, 4)
		binary.LittleEndian.PutUint32(raw, uint32(value))
		return raw, nil
	case RasterPixel32BF:
		raw := make([]byte, 4)
		binary.LittleEndian.PutUint32(raw, math.Float32bits(float32(value)))
		return raw, nil
	case RasterPixel64BF:
		raw := make([]byte, 8)
		binary.LittleEndian.PutUint64(raw, math.Float64bits(value))
		return raw, nil
	default:
		return nil, fmt.Errorf("unsupported raster pixel type %d", pixelType)
	}
}

func decodeRasterPixel(raw []byte, pixelType RasterPixelType, endian byte) (float64, error) {
	var order binary.ByteOrder = binary.LittleEndian
	if endian == 0 {
		order = binary.BigEndian
	}
	size := pixelType.PixelSize()
	if len(raw) < size || size == 0 {
		return 0, fmt.Errorf("postgres: truncated raster pixel")
	}
	switch pixelType {
	case RasterPixel1BB:
		return float64(raw[0] & 1), nil
	case RasterPixel2BUI:
		return float64(raw[0] & 3), nil
	case RasterPixel4BUI:
		return float64(raw[0] & 15), nil
	case RasterPixel8BSI:
		return float64(int8(raw[0])), nil
	case RasterPixel8BUI:
		return float64(raw[0]), nil
	case RasterPixel16BSI:
		return float64(int16(order.Uint16(raw))), nil
	case RasterPixel16BUI:
		return float64(order.Uint16(raw)), nil
	case RasterPixel16BF:
		return float64(float16BitsToFloat32(order.Uint16(raw))), nil
	case RasterPixel32BSI:
		return float64(int32(order.Uint32(raw))), nil
	case RasterPixel32BUI:
		return float64(order.Uint32(raw)), nil
	case RasterPixel32BF:
		return float64(math.Float32frombits(order.Uint32(raw))), nil
	case RasterPixel64BF:
		return math.Float64frombits(order.Uint64(raw)), nil
	default:
		return 0, fmt.Errorf("unsupported raster pixel type %d", pixelType)
	}
}

func float32ToFloat16Bits(value float32) uint16 {
	bits := math.Float32bits(value)
	sign := uint16((bits >> 16) & 0x8000)
	exponent := int((bits>>23)&0xff) - 127 + 15
	mantissa := bits & 0x7fffff
	if exponent <= 0 {
		if exponent < -10 {
			return sign
		}
		mantissa |= 0x800000
		shift := uint(14 - exponent)
		return sign | uint16(mantissa>>shift)
	}
	if exponent >= 31 {
		return sign | 0x7c00
	}
	return sign | uint16(exponent<<10) | uint16(mantissa>>13)
}

func float16BitsToFloat32(bits uint16) float32 {
	sign := uint32(bits&0x8000) << 16
	exponent := uint32((bits >> 10) & 0x1f)
	mantissa := uint32(bits & 0x3ff)
	switch exponent {
	case 0:
		if mantissa == 0 {
			return math.Float32frombits(sign)
		}
		for mantissa&0x400 == 0 {
			mantissa <<= 1
			exponent--
		}
		exponent++
		mantissa &= 0x3ff
		return math.Float32frombits(sign | ((exponent + 127 - 15) << 23) | (mantissa << 13))
	case 31:
		return math.Float32frombits(sign | 0x7f800000 | (mantissa << 13))
	default:
		return math.Float32frombits(sign | ((exponent + 127 - 15) << 23) | (mantissa << 13))
	}
}

// Resample returns a new raster with the requested dimensions using
// nearest-neighbor sampling for every in-database band.
func (r Raster) Resample(width, height int) (Raster, error) {
	if width <= 0 || height <= 0 {
		return Raster{}, fmt.Errorf("postgres: raster dimensions %dx%d are out of range", width, height)
	}
	bands := make([]RasterBand, len(r.Bands))
	for i, band := range r.Bands {
		values := make([]float64, width*height)
		for y := 0; y < height; y++ {
			sourceY := 0
			if r.Height > 1 {
				sourceY = y * (r.Height - 1) / (height - 1)
			}
			if height == 1 {
				sourceY = 0
			}
			for x := 0; x < width; x++ {
				sourceX := 0
				if r.Width > 1 {
					sourceX = x * (r.Width - 1) / (width - 1)
				}
				if width == 1 {
					sourceX = 0
				}
				values[y*width+x] = band.Values[sourceY*r.Width+sourceX]
			}
		}
		bands[i] = RasterBand{PixelType: band.PixelType, NoData: band.NoData, Values: values}
	}
	result := Raster{
		Width: width, Height: height, SRID: r.SRID,
		ScaleX: r.ScaleX, ScaleY: r.ScaleY, SkewX: r.SkewX, SkewY: r.SkewY,
		IPX: r.IPX, IPY: r.IPY, Bands: bands,
	}
	return result, nil
}

// MapBand applies fn to every pixel in one band, preserving NoData values.
// NoData pixels remain NoData.
func (r Raster) MapBand(band int, fn func(float64) float64) (Raster, error) {
	if band < 0 || band >= len(r.Bands) {
		return Raster{}, fmt.Errorf("postgres: raster band %d out of range", band)
	}
	if fn == nil {
		return Raster{}, fmt.Errorf("postgres: nil raster map function")
	}
	copied := r.cloneRaster()
	target := &copied.Bands[band]
	for i, value := range target.Values {
		if target.NoData != nil && value == *target.NoData {
			continue
		}
		target.Values[i] = fn(value)
	}
	return copied, nil
}

// OverlayBands combines one band from each raster with fn. Both rasters must
// have the same dimensions and SRID; the result keeps the receiver's
// geotransform.
func (r Raster) OverlayBands(other Raster, bandA, bandB int, fn func(float64, float64) float64) (Raster, error) {
	if r.Width != other.Width || r.Height != other.Height {
		return Raster{}, fmt.Errorf("postgres: overlay rasters have different dimensions")
	}
	if r.SRID != other.SRID {
		return Raster{}, fmt.Errorf("postgres: overlay rasters have different SRIDs")
	}
	if bandA < 0 || bandA >= len(r.Bands) || bandB < 0 || bandB >= len(other.Bands) {
		return Raster{}, fmt.Errorf("postgres: raster overlay band out of range")
	}
	if fn == nil {
		return Raster{}, fmt.Errorf("postgres: nil raster overlay function")
	}
	copied := r.cloneRaster()
	a := r.Bands[bandA]
	b := other.Bands[bandB]
	var noData *float64
	if a.NoData != nil {
		value := *a.NoData
		noData = &value
	}
	values := make([]float64, len(a.Values))
	for i := range values {
		if (a.NoData != nil && a.Values[i] == *a.NoData) || (b.NoData != nil && b.Values[i] == *b.NoData) {
			if noData != nil {
				values[i] = *noData
			}
			continue
		}
		values[i] = fn(a.Values[i], b.Values[i])
	}
	copied.Bands[bandA] = RasterBand{PixelType: a.PixelType, NoData: noData, Values: values}
	return copied, nil
}

func (r Raster) cloneRaster() Raster {
	out := r
	out.Bands = make([]RasterBand, len(r.Bands))
	for i, band := range r.Bands {
		copyBand := band
		copyBand.Values = append([]float64(nil), band.Values...)
		if band.NoData != nil {
			value := *band.NoData
			copyBand.NoData = &value
		}
		out.Bands[i] = copyBand
	}
	return out
}
