package render

import (
	"fmt"
	"image"
	"image/color"
	stddraw "image/draw"
	"strconv"

	xdraw "golang.org/x/image/draw"
)

const (
	GridFitCover   = "cover"
	GridFitContain = "contain"
	GridFitStretch = "stretch"

	LabelTopLeft     = "top_left"
	LabelTopRight    = "top_right"
	LabelBottomLeft  = "bottom_left"
	LabelBottomRight = "bottom_right"
	LabelCenter      = "center"
)

type GridComposeOptions struct {
	Rows            int
	Columns         int
	TileWidth       int
	TileHeight      int
	TileRadius      int // 图块圆角半径，0 为直角；不能超过 tile 短边的一半
	Gap             int
	Padding         int
	Fit             string
	Background      color.RGBA
	ShowLabels      bool
	LabelScale      int
	LabelPosition   string
	LabelForeground color.RGBA
	LabelBackground color.RGBA
}

type GridPlacement struct {
	Number int
	X      int
	Y      int
	Width  int
	Height int
}

func ComposeGrid(images []image.Image, opts GridComposeOptions) (*image.RGBA, []GridPlacement, error) {
	if opts.Rows <= 0 || opts.Columns <= 0 {
		return nil, nil, fmt.Errorf("rows 和 columns 必须大于 0")
	}
	if opts.TileWidth <= 0 || opts.TileHeight <= 0 {
		return nil, nil, fmt.Errorf("tile width 和 height 必须大于 0")
	}
	if opts.Gap < 0 || opts.Padding < 0 {
		return nil, nil, fmt.Errorf("gap 和 padding 不能为负数")
	}
	if len(images) > opts.Rows*opts.Columns {
		return nil, nil, fmt.Errorf("图片数量 %d 超过布局容量 %d", len(images), opts.Rows*opts.Columns)
	}
	tileMin := minInt(opts.TileWidth, opts.TileHeight)
	if opts.TileRadius < 0 || opts.TileRadius*2 > tileMin {
		return nil, nil, fmt.Errorf("tile radius 必须在 0~%d", tileMin/2)
	}

	if opts.Fit == "" {
		opts.Fit = GridFitCover
	}
	switch opts.Fit {
	case GridFitCover, GridFitContain, GridFitStretch:
	default:
		return nil, nil, fmt.Errorf("未知 fit 模式: %s", opts.Fit)
	}
	if opts.LabelScale <= 0 {
		opts.LabelScale = 3
	}
	if opts.LabelPosition == "" {
		opts.LabelPosition = LabelTopLeft
	}
	switch opts.LabelPosition {
	case LabelTopLeft, LabelTopRight, LabelBottomLeft, LabelBottomRight, LabelCenter:
	default:
		return nil, nil, fmt.Errorf("未知 label_position: %s", opts.LabelPosition)
	}

	width := opts.Padding*2 + opts.Columns*opts.TileWidth + (opts.Columns-1)*opts.Gap
	height := opts.Padding*2 + opts.Rows*opts.TileHeight + (opts.Rows-1)*opts.Gap
	canvas := image.NewRGBA(image.Rect(0, 0, width, height))
	stddraw.Draw(canvas, canvas.Bounds(), image.NewUniform(opts.Background), image.Point{}, stddraw.Src)

	placements := make([]GridPlacement, 0, len(images))
	// 圆角图块先画进独立缓冲再做 alpha 遮罩，四角透出画布背景；
	// drawFitted 每次都以 Src 覆盖整个缓冲，因此可以在图块之间复用。
	var masked *image.RGBA
	var corner []uint8
	if opts.TileRadius > 0 {
		masked = image.NewRGBA(image.Rect(0, 0, opts.TileWidth, opts.TileHeight))
		corner = roundedCornerCoverage(opts.TileRadius)
	}
	for i, src := range images {
		if src == nil {
			return nil, nil, fmt.Errorf("第 %d 张图片为空", i+1)
		}
		row := i / opts.Columns
		col := i % opts.Columns
		x := opts.Padding + col*(opts.TileWidth+opts.Gap)
		y := opts.Padding + row*(opts.TileHeight+opts.Gap)
		tileRect := image.Rect(x, y, x+opts.TileWidth, y+opts.TileHeight)

		if masked == nil {
			drawFitted(canvas, tileRect, src, opts.Fit, opts.Background)
		} else {
			drawFitted(masked, masked.Bounds(), src, opts.Fit, opts.Background)
			applyRoundedCorners(masked, opts.TileRadius, corner)
			stddraw.Draw(canvas, tileRect, masked, image.Point{}, stddraw.Over)
		}
		if opts.ShowLabels {
			drawNumberLabel(canvas, tileRect, i+1, opts)
		}
		placements = append(placements, GridPlacement{
			Number: i + 1,
			X:      x,
			Y:      y,
			Width:  opts.TileWidth,
			Height: opts.TileHeight,
		})
	}

	return canvas, placements, nil
}

// downscaleRatioThreshold 控制何时触发降采样：当源图在裁切维度上被缩小超过该倍数时，
// 先用多级 halve 面积平均把源图降到 ~2x 目标，再做最终 CatmullRom。
// 这样避免对全分辨率源图跑昂贵的 cubic 核（实测 1800×1200->200 单次 CatmullRom ~62ms，
// 降采样后 ~23ms，且 halve 在恰好 2x 时等价于等权面积平均，无锯齿）。
const downscaleRatioThreshold = 2.0

// decimateAreaAverage 用多级 halve（每级恰好 2x，等权面积平均，无锯齿）把 src 降到
// 两个维度都不超过 ~2x 目标尺寸为止，返回更小的中间图。无需降采样时原样返回 src。
// 仅用于缩小：上采样请用 cubic 核。
func decimateAreaAverage(src image.Image, targetW, targetH int) image.Image {
	tw := targetW * 2
	tth := targetH * 2
	img := src
	for {
		b := img.Bounds()
		w, h := b.Dx(), b.Dy()
		if w <= tw && h <= tth {
			break
		}
		nw := w / 2
		nh := h / 2
		// 再 halve 会跌破目标尺寸就停，避免把图缩到比目标还小。
		if nw < targetW || nh < targetH || nw < 1 || nh < 1 {
			break
		}
		tmp := image.NewRGBA(image.Rect(0, 0, nw, nh))
		xdraw.ApproxBiLinear.Scale(tmp, tmp.Bounds(), img, b, stddraw.Src, nil)
		img = tmp
	}
	return img
}

func drawFitted(dst *image.RGBA, dstRect image.Rectangle, src image.Image, fit string, background color.RGBA) {
	sb := src.Bounds()
	sw, sh := sb.Dx(), sb.Dy()
	dw, dh := dstRect.Dx(), dstRect.Dy()
	if sw <= 0 || sh <= 0 || dw <= 0 || dh <= 0 {
		return
	}

	if fit == GridFitStretch {
		xdraw.CatmullRom.Scale(dst, dstRect, src, sb, stddraw.Over, nil)
		return
	}

	sx := float64(dw) / float64(sw)
	sy := float64(dh) / float64(sh)
	scale := sx
	if fit == GridFitCover {
		if sy > scale {
			scale = sy
		}
	} else if sy < scale {
		scale = sy
	}

	resizedW := maxInt(1, int(float64(sw)*scale+0.5))
	resizedH := maxInt(1, int(float64(sh)*scale+0.5))

	// 大幅缩小时先面积平均降采样，避免对全分辨率源图跑 cubic 核。
	srcImg := src
	srcBounds := sb
	if scale > 0 && 1.0/scale >= downscaleRatioThreshold {
		srcImg = decimateAreaAverage(src, resizedW, resizedH)
		srcBounds = srcImg.Bounds()
	}

	resized := image.NewRGBA(image.Rect(0, 0, resizedW, resizedH))
	xdraw.CatmullRom.Scale(resized, resized.Bounds(), srcImg, srcBounds, stddraw.Src, nil)

	if fit == GridFitContain {
		stddraw.Draw(dst, dstRect, image.NewUniform(background), image.Point{}, stddraw.Src)
		x := dstRect.Min.X + (dw-resizedW)/2
		y := dstRect.Min.Y + (dh-resizedH)/2
		stddraw.Draw(dst, image.Rect(x, y, x+resizedW, y+resizedH), resized, image.Point{}, stddraw.Over)
		return
	}

	sourceX := maxInt(0, (resizedW-dw)/2)
	sourceY := maxInt(0, (resizedH-dh)/2)
	stddraw.Draw(dst, dstRect, resized, image.Pt(sourceX, sourceY), stddraw.Src)
}

var digitGlyphs = map[rune][7]string{
	'0': {"11111", "10001", "10011", "10101", "11001", "10001", "11111"},
	'1': {"00100", "01100", "00100", "00100", "00100", "00100", "01110"},
	'2': {"11111", "00001", "00001", "11111", "10000", "10000", "11111"},
	'3': {"11111", "00001", "00001", "01111", "00001", "00001", "11111"},
	'4': {"10001", "10001", "10001", "11111", "00001", "00001", "00001"},
	'5': {"11111", "10000", "10000", "11111", "00001", "00001", "11111"},
	'6': {"11111", "10000", "10000", "11111", "10001", "10001", "11111"},
	'7': {"11111", "00001", "00010", "00100", "01000", "01000", "01000"},
	'8': {"11111", "10001", "10001", "11111", "10001", "10001", "11111"},
	'9': {"11111", "10001", "10001", "11111", "00001", "00001", "11111"},
}

func drawNumberLabel(dst *image.RGBA, tile image.Rectangle, number int, opts GridComposeOptions) {
	text := strconv.Itoa(number)
	scale := opts.LabelScale
	textWidth := len(text)*5*scale + (len(text)-1)*scale
	textHeight := 7 * scale
	boxPadding := maxInt(2, scale)
	boxWidth := textWidth + boxPadding*2
	boxHeight := textHeight + boxPadding*2
	margin := maxInt(2, scale)

	x, y := tile.Min.X+margin, tile.Min.Y+margin
	switch opts.LabelPosition {
	case LabelTopRight:
		x = tile.Max.X - margin - boxWidth
	case LabelBottomLeft:
		y = tile.Max.Y - margin - boxHeight
	case LabelBottomRight:
		x = tile.Max.X - margin - boxWidth
		y = tile.Max.Y - margin - boxHeight
	case LabelCenter:
		x = tile.Min.X + (tile.Dx()-boxWidth)/2
		y = tile.Min.Y + (tile.Dy()-boxHeight)/2
	}

	if x < tile.Min.X {
		x = tile.Min.X
	}
	if y < tile.Min.Y {
		y = tile.Min.Y
	}
	if x+boxWidth > tile.Max.X {
		boxWidth = tile.Max.X - x
	}
	if y+boxHeight > tile.Max.Y {
		boxHeight = tile.Max.Y - y
	}
	if boxWidth <= 0 || boxHeight <= 0 {
		return
	}

	box := image.Rect(x, y, x+boxWidth, y+boxHeight)
	stddraw.Draw(dst, box, image.NewUniform(opts.LabelBackground), image.Point{}, stddraw.Over)
	drawDigits(dst, x+boxPadding, y+boxPadding, text, scale, opts.LabelForeground)
}

func drawDigits(dst *image.RGBA, x, y int, text string, scale int, foreground color.RGBA) {
	cursor := x
	for _, r := range text {
		glyph, ok := digitGlyphs[r]
		if !ok {
			continue
		}
		for gy, line := range glyph {
			for gx, bit := range line {
				if bit != '1' {
					continue
				}
				cell := image.Rect(
					cursor+gx*scale,
					y+gy*scale,
					cursor+(gx+1)*scale,
					y+(gy+1)*scale,
				)
				stddraw.Draw(dst, cell, image.NewUniform(foreground), image.Point{}, stddraw.Over)
			}
		}
		cursor += 6 * scale
	}
}

// roundedCornerCoverage 计算圆角图块一个角上 radius×radius 区域内每个像素的覆盖率（0~255），
// 四个角互为镜像，共用这一张表。每个像素取 4×4 个子采样点统计落在圆角内的比例，
// 得到抗锯齿的弧形边缘；下标为 行*radius+列，行、列均从角点向内数。
func roundedCornerCoverage(radius int) []uint8 {
	const samples = 4
	r := float64(radius)
	coverage := make([]uint8, radius*radius)
	for row := 0; row < radius; row++ {
		for col := 0; col < radius; col++ {
			inside := 0
			for sy := 0; sy < samples; sy++ {
				for sx := 0; sx < samples; sx++ {
					dx := float64(col) + (float64(sx)+0.5)/samples - r
					dy := float64(row) + (float64(sy)+0.5)/samples - r
					if dx*dx+dy*dy <= r*r {
						inside++
					}
				}
			}
			coverage[row*radius+col] = uint8((inside*255 + samples*samples/2) / (samples * samples))
		}
	}
	return coverage
}

// applyRoundedCorners 用角部覆盖率表缩放图块四角的预乘 RGBA，弧线以外的像素变为全 0。
// RGB 必须随 alpha 一起缩放：draw.Over 假定源是预乘的，alpha 为 0 而 RGB 不为 0 的像素会被加到背景上。
// 覆盖率为 255 的像素原样保留。
func applyRoundedCorners(tile *image.RGBA, radius int, corner []uint8) {
	width, height := tile.Rect.Dx(), tile.Rect.Dy()
	pix := tile.Pix
	stride := tile.Stride
	for y := 0; y < height; y++ {
		row := y
		if row >= height-radius {
			row = height - 1 - row
		}
		if row >= radius {
			continue
		}
		for x := 0; x < width; x++ {
			col := x
			if col >= width-radius {
				col = width - 1 - col
			}
			if col >= radius {
				continue
			}
			cov := uint32(corner[row*radius+col])
			if cov == 255 {
				continue
			}
			i := y*stride + x*4
			for k := 0; k < 4; k++ {
				pix[i+k] = uint8(uint32(pix[i+k]) * cov / 255)
			}
		}
	}
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
