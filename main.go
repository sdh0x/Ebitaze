package main

import (
	"embed"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"strconv"
	"time"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/ebitenutil"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
)

//go:embed assets/*.png
var assetsFS embed.FS

const (
	screenSize = 480
	mapScale   = 4.0

	startX = 240.0
	startY = 220.0

	normalSpeed      = 3.8
	greenSpeed       = 7.0
	boostSpeed       = 30.0
	boostFrames      = 60
	greenBoostFrames = 60

	miniW       = 120
	miniH       = 120
	minimapZoom = 0.2

	lensCenterX float32 = 0.5
	lensCenterY float32 = 0.5

	normalMapPath   = "assets/map.png"
	solutionMapPath = "assets/solutionMap.png"
)

// Layout of the controls hint, sized for ebitenutil's 6x16 debug font.
const (
	hintX      = 6
	hintY      = 46
	hintPad    = 8
	hintCols   = 31
	hintRows   = 8
	debugCharW = 6
	debugCharH = 16

	hintW = hintCols*debugCharW + 2*hintPad
	hintH = hintRows*debugCharH + 2*hintPad

	hintText = "CONTROLS\n" +
		"Q / LEFT    turn left\n" +
		"W / UP      forward\n" +
		"E / RIGHT   turn right\n" +
		"A           boost (no refill)\n" +
		"\n" +
		"Timer starts on your first move\n" +
		"Press any key to hide this"
)

const (
	bgStartR uint8 = 22
	bgStartG uint8 = 36
	bgStartB uint8 = 60

	fadeStepR uint8 = 1
	fadeStepG uint8 = 2
	fadeStepB uint8 = 3

	initialFadeInterval  = 28
	solutionFadeInterval = 8
	normalFadeInterval   = 50
)

var (
	bgR, bgG, bgB = bgStartR, bgStartG, bgStartB

	fadeTick     int
	fadeInterval = initialFadeInterval

	greenBoostTime int

	crtShader *ebiten.Shader
)

const crtShaderSrc = `
package main

var LensCenterX float
var LensCenterY float

func Fragment(position vec4, texCoord vec2, color vec4) vec4 {
	origin := imageSrc0Origin()
	size := imageSrc0Size()

	uv := (texCoord - origin) / size

	center := vec2(LensCenterX, LensCenterY)

	uv -= center

	distortion := 0.45
	uv += uv * (uv.x * uv.x + uv.y * uv.y) * distortion

	distortedUV := uv + center

	if distortedUV.x < 0.0 || distortedUV.x > 1.0 ||
		distortedUV.y < 0.0 || distortedUV.y > 1.0 {
		return vec4(0.0, 0.0, 0.0, 1.0)
	}

	finalTexCoord := (distortedUV * size) + origin

	return imageSrc0At(finalTexCoord)
}
`

// levelMap keeps a CPU-side copy of the pixels next to the GPU sprite,
// so collision checks don't have to read pixels back from the GPU.
type levelMap struct {
	sprite *ebiten.Image
	pixels image.Image
}

type Game struct {
	playerSprite *ebiten.Image
	x            float64
	y            float64
	rotation     float64
	offscreen    *ebiten.Image

	boostTime int
	run       bool

	showHints bool
	keyBuf    []ebiten.Key
	hintPanel *ebiten.Image

	startTime   time.Time
	isStopped   bool
	elapsedTime float64

	currentMap      *levelMap
	normalMap       *levelMap
	solutionMap     *levelMap
	kmapSprite      *ebiten.Image
	minimapViewport *ebiten.Image
	redDot          *ebiten.Image
}

func decodePNG(path string) (image.Image, error) {
	f, err := assetsFS.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	defer f.Close()

	img, err := png.Decode(f)
	if err != nil {
		return nil, fmt.Errorf("decode %s: %w", path, err)
	}
	return img, nil
}

func loadImg(path string) (*ebiten.Image, error) {
	img, err := decodePNG(path)
	if err != nil {
		return nil, err
	}
	return ebiten.NewImageFromImage(img), nil
}

func loadMap(path string) (*levelMap, error) {
	img, err := decodePNG(path)
	if err != nil {
		return nil, err
	}
	return &levelMap{sprite: ebiten.NewImageFromImage(img), pixels: img}, nil
}

func (g *Game) isWalkable(targetX, targetY float64) bool {
	const pad = 9.0

	x1 := int((targetX - pad) / mapScale)
	y1 := int((targetY - pad) / mapScale)
	x2 := int((targetX + pad) / mapScale)
	y2 := int((targetY + pad) / mapScale)

	pixels := g.currentMap.pixels
	bounds := pixels.Bounds()
	if x1 < 0 || y1 < 0 || x2 >= bounds.Dx() || y2 >= bounds.Dy() {
		return false
	}

	corners := [4][2]int{{x1, y1}, {x2, y1}, {x1, y2}, {x2, y2}}
	for _, c := range corners {
		r, gr, b, _ := pixels.At(c[0], c[1]).RGBA()
		if isWhite(r, gr, b) {
			return false
		}
	}

	return true
}

func (g *Game) Update() error {
	if g.showHints {
		g.keyBuf = inpututil.AppendJustPressedKeys(g.keyBuf[:0])
		if len(g.keyBuf) > 0 {
			g.showHints = false
		}
	}

	if g.startTime.IsZero() && (g.x != startX || g.y != startY) {
		g.startTime = time.Now()
	}

	if g.x <= 2400 && g.x >= 2100 && g.y <= 4500 && g.y >= 4376 {
		if !g.isStopped {
			g.elapsedTime = time.Since(g.startTime).Seconds()
			g.isStopped = true
		}
	}

	px := int(g.x / mapScale)
	py := int(g.y / mapScale)
	r, gr, b, _ := g.currentMap.pixels.At(px, py).RGBA()
	if isGreen(r, gr, b) {
		greenBoostTime = greenBoostFrames
	}

	speed := normalSpeed
	if greenBoostTime > 0 {
		speed = greenSpeed
		greenBoostTime--
	}

	if ebiten.IsKeyPressed(ebiten.KeyA) && g.run {
		speed = boostSpeed
		g.boostTime++

		if g.boostTime >= boostFrames {
			g.run = false
			speed = normalSpeed
		}
	}

	nextX, nextY := g.x, g.y

	if ebiten.IsKeyPressed(ebiten.KeyLeft) || ebiten.IsKeyPressed(ebiten.KeyQ) {
		g.rotation -= 0.04
	}
	if ebiten.IsKeyPressed(ebiten.KeyRight) || ebiten.IsKeyPressed(ebiten.KeyE) {
		g.rotation += 0.04
	}

	if ebiten.IsKeyPressed(ebiten.KeyUp) || ebiten.IsKeyPressed(ebiten.KeyW) {
		nextX += math.Sin(g.rotation) * speed
		nextY -= math.Cos(g.rotation) * speed
	}

	if g.isWalkable(nextX, g.y) {
		g.x = nextX
	}
	if g.isWalkable(g.x, nextY) {
		g.y = nextY
	}

	g.updateBackgroundFade()

	return nil
}

func (g *Game) updateBackgroundFade() {
	fadeTick++
	if fadeTick < fadeInterval {
		return
	}

	if fadeInterval == solutionFadeInterval {
		bgR, bgG, bgB = bgStartR, bgStartG, bgStartB
		g.currentMap = g.normalMap
		fadeInterval = normalFadeInterval
	}

	bgR -= fadeStepR
	bgG -= fadeStepG
	bgB -= fadeStepB

	if bgG == 0 {
		g.currentMap = g.solutionMap
		fadeInterval = solutionFadeInterval
	}

	fadeTick = 0
}

func (g *Game) Draw(screen *ebiten.Image) {
	bg := color.RGBA{bgR, bgG, bgB, 255}
	screen.Fill(bg)
	g.offscreen.Fill(bg)

	playerOp := &ebiten.DrawImageOptions{}
	playerOp.GeoM.Translate(-12.5, -12.5)
	playerOp.GeoM.Scale(1.2, 1.2)
	playerOp.GeoM.Translate(screenSize/2, screenSize/2)

	mapOp := &ebiten.DrawImageOptions{}
	mapOp.GeoM.Scale(mapScale, mapScale)
	mapOp.GeoM.Translate(-g.x, -g.y)
	mapOp.GeoM.Rotate(-g.rotation)
	mapOp.GeoM.Translate(screenSize/2, screenSize/2)

	g.offscreen.DrawImage(g.currentMap.sprite, mapOp)
	g.offscreen.DrawImage(g.playerSprite, playerOp)

	g.drawMinimap(g.offscreen)

	shaderOp := &ebiten.DrawRectShaderOptions{}
	shaderOp.Images[0] = g.offscreen
	shaderOp.Uniforms = map[string]any{
		"LensCenterX": lensCenterX,
		"LensCenterY": lensCenterY,
	}
	screen.DrawRectShader(screenSize, screenSize, crtShader, shaderOp)

	var elapsed float64
	if g.isStopped {
		elapsed = g.elapsedTime
	} else if !g.startTime.IsZero() {
		elapsed = time.Since(g.startTime).Seconds()
	}

	minutes := int(elapsed) / 60
	seconds := int(elapsed) % 60
	timerStr := fmt.Sprintf("%02d:%02d", minutes, seconds)

	ebitenutil.DebugPrintAt(screen, timerStr, 10, 10)
	ebitenutil.DebugPrintAt(screen, "Boost :"+strconv.Itoa(boostFrames-g.boostTime), 10, 25)

	g.drawHints(screen)
}

func (g *Game) drawHints(screen *ebiten.Image) {
	if !g.showHints {
		return
	}

	op := &ebiten.DrawImageOptions{}
	op.GeoM.Translate(hintX, hintY)
	screen.DrawImage(g.hintPanel, op)

	ebitenutil.DebugPrintAt(screen, hintText, hintX+hintPad, hintY+hintPad)
}

func (g *Game) drawMinimap(target *ebiten.Image) {
	g.minimapViewport.Fill(color.RGBA{0, 0, 0, 255})

	mapBounds := g.currentMap.sprite.Bounds()
	kmapBounds := g.kmapSprite.Bounds()
	mapImgW := float64(mapBounds.Dx())
	mapImgH := float64(mapBounds.Dy())
	kmapImgW := float64(kmapBounds.Dx())
	kmapImgH := float64(kmapBounds.Dy())

	kmapPlayerX := (g.x / mapScale) * (kmapImgW / mapImgW)
	kmapPlayerY := (g.y / mapScale) * (kmapImgH / mapImgH)

	op := &ebiten.DrawImageOptions{}
	op.GeoM.Scale(minimapZoom, minimapZoom)
	op.GeoM.Translate(
		float64(miniW)/2-kmapPlayerX*minimapZoom,
		float64(miniH)/2-kmapPlayerY*minimapZoom,
	)
	g.minimapViewport.DrawImage(g.kmapSprite, op)

	dotOp := &ebiten.DrawImageOptions{}
	dotOp.GeoM.Translate(float64(miniW)/2-3, float64(miniH)/2-3)
	g.minimapViewport.DrawImage(g.redDot, dotOp)

	posOp := &ebiten.DrawImageOptions{}
	posOp.GeoM.Translate(0, float64(screenSize-miniH))
	target.DrawImage(g.minimapViewport, posOp)
}

func isGreen(r, g, b uint32) bool {
	r8 := r >> 8
	g8 := g >> 8
	b8 := b >> 8
	return r8 < 50 && g8 > 200 && b8 < 50
}

func isWhite(r, g, b uint32) bool {
	r8 := r >> 8
	g8 := g >> 8
	b8 := b >> 8
	return r8 > 240 && g8 > 240 && b8 > 240
}

func (g *Game) Layout(outsW, outsH int) (screenW, screenH int) {
	return screenSize, screenSize
}

func run() error {
	var err error

	crtShader, err = ebiten.NewShader([]byte(crtShaderSrc))
	if err != nil {
		return fmt.Errorf("compile CRT shader: %w", err)
	}

	game := &Game{
		offscreen:       ebiten.NewImage(screenSize, screenSize),
		minimapViewport: ebiten.NewImage(miniW, miniH),
		redDot:          ebiten.NewImage(6, 6),
		x:               startX,
		y:               startY,
		run:             true,
		showHints:       true,
		hintPanel:       ebiten.NewImage(hintW, hintH),
	}
	game.redDot.Fill(color.RGBA{0, 99, 55, 0})
	game.hintPanel.Fill(color.RGBA{0, 0, 0, 150})

	// Load images into memory from embedded FS
	if game.normalMap, err = loadMap(normalMapPath); err != nil {
		return err
	}
	if game.solutionMap, err = loadMap(solutionMapPath); err != nil {
		return err
	}
	if game.playerSprite, err = loadImg("assets/player.png"); err != nil {
		return err
	}
	if game.kmapSprite, err = loadImg("assets/kmap.png"); err != nil {
		return err
	}
	game.currentMap = game.normalMap

	ebiten.SetWindowSize(680, 680)
	ebiten.SetWindowSizeLimits(680, 680, 680, 680)
	ebiten.SetCursorShape(ebiten.CursorShapeCrosshair)

	return ebiten.RunGame(game)
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}
