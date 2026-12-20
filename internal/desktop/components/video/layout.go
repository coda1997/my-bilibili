package video

const (
	GridTop = float32(8)
	Padding = float32(18)
	Gap     = float32(18)
)

func Dimensions(width float32, list bool) (columns int, cardWidth, cardHeight, coverHeight float32) {
	columns = 2
	if width >= 1020 {
		columns = 4
	} else if width >= 800 {
		columns = 3
	}
	if list {
		columns = 1
	}
	cardWidth = max(1, (width-2*Padding-Gap*float32(columns-1))/float32(columns))
	if list {
		return columns, cardWidth, 108, 108
	}
	coverHeight = cardWidth * 9 / 16
	return columns, cardWidth, coverHeight + 72, coverHeight
}
