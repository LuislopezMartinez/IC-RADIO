// Package rfband defines the Icom band ranges and their display coverage.
package rfband

// Band memory ranges are wider than the IARU Region 1 display references.
var bands = [...]struct {
	code     byte
	memory   [2]int64
	coverage [2]int64
}{
	{0x01, [2]int64{1800000, 1999999}, [2]int64{1810000, 2000000}},
	{0x02, [2]int64{3400000, 4099999}, [2]int64{3500000, 3800000}},
	{0x03, [2]int64{6900000, 7499999}, [2]int64{7000000, 7200000}},
	{0x04, [2]int64{9900000, 10499999}, [2]int64{10100000, 10150000}},
	{0x05, [2]int64{13900000, 14499999}, [2]int64{14000000, 14350000}},
	{0x06, [2]int64{17900000, 18499999}, [2]int64{18068000, 18168000}},
	{0x07, [2]int64{20900000, 21499999}, [2]int64{21000000, 21450000}},
	{0x08, [2]int64{24400000, 25099999}, [2]int64{24890000, 24990000}},
	{0x09, [2]int64{28000000, 29999999}, [2]int64{28000000, 29700000}},
	{0x10, [2]int64{50000000, 54000000}, [2]int64{50000000, 52000000}},
}

func Limits(code byte) ([2]int64, bool) {
	for _, band := range bands {
		if band.code == code {
			return band.coverage, true
		}
	}
	return [2]int64{}, false
}

func CodeAt(frequency int64) byte {
	for _, band := range bands {
		if frequency >= band.memory[0] && frequency <= band.memory[1] {
			return band.code
		}
	}
	return 0
}
