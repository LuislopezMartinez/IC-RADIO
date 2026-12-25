package civ

// SignalMeterTicks is the Icom S-meter scale used by the consoles.
var SignalMeterTicks = [...]struct {
	Raw   int
	Label string
}{
	{12, "S1"}, {41, "S3"}, {71, "S5"}, {95, "S7"}, {120, "S9"},
	{165, "+20"}, {205, "+40"}, {241, "+60"},
}
