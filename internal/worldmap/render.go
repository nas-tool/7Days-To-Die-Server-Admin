package worldmap

import (
	"context"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
)

const (
	heightScale = 1000.0
	waterLevel  = 28.0
)

type biomeTint struct {
	source [3]uint8
	tint   color.RGBA
}

var biomeTints = []biomeTint{
	{[3]uint8{0, 64, 0}, color.RGBA{0x3f, 0x5a, 0x2a, 0xff}},
	{[3]uint8{255, 228, 119}, color.RGBA{0x9a, 0x86, 0x4b, 0xff}},
	{[3]uint8{255, 168, 0}, color.RGBA{0xc9, 0xa0, 0x62, 0xff}},
	{[3]uint8{186, 0, 255}, color.RGBA{0x76, 0x5c, 0x83, 0xff}},
	{[3]uint8{255, 255, 255}, color.RGBA{0xbf, 0xc8, 0xcf, 0xff}},
}

func renderWorld(ctx context.Context, dtmPath, biomesPath string, size, out int) (*image.RGBA, error) {
	dtm, err := os.Open(dtmPath)
	if err != nil {
		return nil, err
	}
	defer dtm.Close()

	biomeImg, err := decodePNG(biomesPath)
	if err != nil {
		return nil, err
	}
	biomeBounds := biomeImg.Bounds()
	biomeWidth := biomeBounds.Dx()
	biomeHeight := biomeBounds.Dy()
	if biomeWidth == 0 || biomeHeight == 0 {
		return nil, fmt.Errorf("biomes.png 尺寸为 0")
	}

	rowBytes := size * 2
	rawA := make([]byte, rowBytes)
	rawB := make([]byte, rowBytes)
	rawC := make([]byte, rowBytes)
	rows := [3][]uint16{make([]uint16, size), make([]uint16, size), make([]uint16, size)}
	loaded := [3]int{-1 << 30, -1 << 30, -1 << 30}

	loadRow := func(slot, z int) error {
		if z < 0 {
			z = 0
		}
		if z >= size {
			z = size - 1
		}
		if loaded[slot] == z {
			return nil
		}
		buffer := [3][]byte{rawA, rawB, rawC}[slot]
		if _, err := dtm.ReadAt(buffer, int64(z)*int64(rowBytes)); err != nil {
			return err
		}
		target := rows[slot]
		for i := 0; i < size; i++ {
			target[i] = uint16(buffer[i*2]) | uint16(buffer[i*2+1])<<8
		}
		loaded[slot] = z
		return nil
	}

	heightAt := func(row []uint16, x int) float64 {
		if x < 0 {
			x = 0
		}
		if x >= size {
			x = size - 1
		}
		value := row[x]
		if value == 65535 {
			return 0
		}
		return (65535.0 - float64(value)) / heightScale
	}

	blocksPerPixel := float64(size) / float64(out)
	img := image.NewRGBA(image.Rect(0, 0, out, out))

	lightLength := math.Sqrt(0.6*0.6 + 0.6*0.6 + 0.53*0.53)
	lx, ly, lz := -0.6/lightLength, -0.6/lightLength, 0.53/lightLength

	for oy := 0; oy < out; oy++ {
		if oy%64 == 0 && ctx.Err() != nil {
			return nil, ctx.Err()
		}
		wz := (float64(oy)+0.5)*blocksPerPixel - float64(size)/2
		bz := int(wz) + size/2
		if err := loadRow(0, bz-2); err != nil {
			return nil, err
		}
		if err := loadRow(1, bz); err != nil {
			return nil, err
		}
		if err := loadRow(2, bz+2); err != nil {
			return nil, err
		}

		for ox := 0; ox < out; ox++ {
			wx := (float64(ox)+0.5)*blocksPerPixel - float64(size)/2
			bx := int(wx) + size/2

			height := heightAt(rows[1], bx)
			dzdx := (heightAt(rows[1], bx+2) - heightAt(rows[1], bx-2)) / 4
			dzdy := (heightAt(rows[2], bx) - heightAt(rows[0], bx)) / 4

			nx, ny, nz := -dzdx*1.6, -dzdy*1.6, 1.0
			normalLength := math.Sqrt(nx*nx + ny*ny + nz*nz)
			illum := (nx*lx + ny*ly + nz*lz) / normalLength
			if illum < 0 {
				illum = 0
			}

			var base color.RGBA
			if height < waterLevel {
				depth := (waterLevel - height) / waterLevel
				if depth > 1 {
					depth = 1
				}
				base = color.RGBA{
					uint8(0x3a - 0x1c*depth),
					uint8(0x64 - 0x2c*depth),
					uint8(0x7e - 0x2c*depth),
					0xff,
				}
				illum = 0.90 + 0.08*illum
			} else {
				base = biomeColor(biomeImg, biomeBounds, bx, bz, size, biomeWidth, biomeHeight)
				illum = 0.42 + 0.9*illum
			}

			img.SetRGBA(ox, oy, color.RGBA{
				scaleChannel(base.R, illum),
				scaleChannel(base.G, illum),
				scaleChannel(base.B, illum),
				0xff,
			})
		}
	}
	return img, nil
}

func decodePNG(path string) (image.Image, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return png.Decode(file)
}

func biomeColor(img image.Image, bounds image.Rectangle, bx, bz, size, width, height int) color.RGBA {
	x := bx * width / size
	y := bz * height / size
	if x < 0 {
		x = 0
	}
	if y < 0 {
		y = 0
	}
	if x >= width {
		x = width - 1
	}
	if y >= height {
		y = height - 1
	}
	r, g, b, _ := img.At(bounds.Min.X+x, bounds.Min.Y+y).RGBA()
	source := [3]uint8{uint8(r >> 8), uint8(g >> 8), uint8(b >> 8)}

	best := 1 << 30
	var chosen color.RGBA
	for _, entry := range biomeTints {
		dr := int(entry.source[0]) - int(source[0])
		dg := int(entry.source[1]) - int(source[1])
		db := int(entry.source[2]) - int(source[2])
		distance := dr*dr + dg*dg + db*db
		if distance < best {
			best = distance
			chosen = entry.tint
		}
	}
	if best > 12000 {
		return color.RGBA{source[0], source[1], source[2], 0xff}
	}
	return chosen
}

func scaleChannel(value uint8, factor float64) uint8 {
	scaled := float64(value) * factor
	if scaled > 255 {
		return 255
	}
	if scaled < 0 {
		return 0
	}
	return uint8(scaled)
}
