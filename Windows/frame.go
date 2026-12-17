package main

// Win32 hit test codes for the narrow resize margin outside the web surface.
// Keep the title area itself in the page so its controls remain clickable.
func resizeHit(x, y, width, height, border int32) uintptr {
	const (
		client      = 1
		left        = 10
		right       = 11
		top         = 12
		topLeft     = 13
		topRight    = 14
		bottom      = 15
		bottomLeft  = 16
		bottomRight = 17
	)
	column, row := 1, 1
	if x < border {
		column = 0
	} else if x >= width-border {
		column = 2
	}
	if y < border {
		row = 0
	} else if y >= height-border {
		row = 2
	}
	return [3][3]uintptr{{topLeft, top, topRight}, {left, client, right}, {bottomLeft, bottom, bottomRight}}[row][column]
}
