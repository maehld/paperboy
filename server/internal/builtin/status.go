package builtin

import (
	"fmt"
	"image"
	"image/color"
	"sort"
	"strings"
	"time"

	"github.com/maehld/paperboy/sdk/plugin"
	"github.com/maehld/paperboy/sdk/render"
	"github.com/maehld/paperboy/sdk/shopicons"
	"github.com/maehld/paperboy/server/internal/format"
)

// statusDevice finds the device a widget asks for: the id when set, otherwise
// the device the page is rendered for.
func statusDevice(req *plugin.Request, id string) *plugin.DeviceStatus {
	if req.ServerStatus == nil {
		return nil
	}
	if id == "" {
		return req.ServerStatus.CurrentDeviceStatus
	}
	if dev, ok := req.ServerStatus.SelectedDevicesStatus[id]; ok {
		return &dev
	}
	if cur := req.ServerStatus.CurrentDeviceStatus; cur != nil && cur.ID == id {
		return cur
	}
	return nil
}

// statusDevices resolves the devices argument of device-status. Without it the
// widget shows the current device. Unknown ids become a row with status
// "unknown", so a typo is visible.
func statusDevices(req *plugin.Request, a plugin.Values) []plugin.DeviceStatus {
	if req.ServerStatus == nil {
		return nil
	}
	ids := a.Strings("devices")
	if len(ids) == 0 {
		if dev := req.ServerStatus.CurrentDeviceStatus; dev != nil {
			return []plugin.DeviceStatus{*dev}
		}
		return nil
	}
	out := make([]plugin.DeviceStatus, 0, len(ids))
	seen := map[string]bool{}
	for _, id := range ids {
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		if dev, ok := req.ServerStatus.SelectedDevicesStatus[id]; ok {
			out = append(out, dev)
			continue
		}
		if cur := req.ServerStatus.CurrentDeviceStatus; cur != nil && cur.ID == id {
			out = append(out, *cur)
			continue
		}
		out = append(out, plugin.DeviceStatus{ID: id, Status: "unknown", SeenS: -1})
	}
	sort.SliceStable(out, func(i, j int) bool {
		si, sj := staleness(out[i]), staleness(out[j])
		if si == sj {
			return out[i].ID < out[j].ID
		}
		return si > sj
	})
	return out
}

// staleness orders the rows of device-status: the device not seen for the
// longest time comes first, an unknown device before all others.
func staleness(d plugin.DeviceStatus) int64 {
	if d.SeenS < 0 {
		return 1<<62 - 1
	}
	return d.SeenS
}

// statusBarImage is one row of the image form.
func statusBarImage(req *plugin.Request, d plugin.DeviceStatus, a plugin.Values) (string, string) {
	return statusName(d), statusRight(req, d, a, " · ")
}

// statusName prefixes a stale device with a mark.
func statusName(d plugin.DeviceStatus) string {
	if mark := statusMark(d); mark != "" {
		return mark + " " + d.ID
	}
	return d.ID
}

func statusRight(req *plugin.Request, d plugin.DeviceStatus, a plugin.Values, sep string) string {
	return strings.Join(statusParts(req, d, a), sep)
}

func statusParts(req *plugin.Request, d plugin.DeviceStatus, a plugin.Values) []string {
	if d.Status == "unknown" {
		return []string{req.T("unbekannt", "unknown")}
	}
	var parts []string
	if a.Bool("battery", true) && d.Battery != nil {
		if v := batteryValue(req, d.Battery); v != "" {
			parts = append(parts, v)
		}
	}
	if a.Bool("runtime", true) && d.RuntimeS > 0 {
		parts = append(parts, format.Runtime(time.Duration(d.RuntimeS)*time.Second, req.Language))
	}
	if a.Bool("seen", true) {
		if v := seenText(req, d.SeenS); v != "" {
			parts = append(parts, v)
		}
	}
	return parts
}

// statusMark keeps a stale row visible even when the right side is empty.
func statusMark(d plugin.DeviceStatus) string {
	switch d.Status {
	case "late":
		return "!"
	case "never", "unregistered", "unknown":
		return "?"
	}
	return ""
}

func noDeviceText(req *plugin.Request) string {
	return req.T("kein Gerät", "no device")
}

// cellNotice draws a short text centered in b, for a cell that has no data to
// show.
func cellNotice(req *plugin.Request, w plugin.WidgetRequest, b image.Rectangle, img *image.Paletted, text string) {
	size := min(float64(b.Dy())*0.6, req.TextPx(w)*1.1)
	render.Text(img, text, b.Min.X+b.Dx()/2, b.Min.Y+b.Dy()/2+int(size*0.36),
		render.Style{Size: size, Shrink: true}, b.Dx(), color.Black, render.Center)
}

// batteryValue is the charge of a device: its percentage, otherwise its
// voltage. German separates the number and the unit with a space.
func batteryValue(req *plugin.Request, b *plugin.BatteryStatus) string {
	if b == nil {
		return ""
	}
	if b.Percent != nil {
		return percentText(req, *b.Percent)
	}
	if b.Volts > 0 {
		return voltsText(req, b.Volts)
	}
	return ""
}

// batteryText is batteryValue for the battery and status bar widgets, including
// the label choice and a dash for a device without a reading.
func batteryText(req *plugin.Request, dev *plugin.DeviceStatus, label string) string {
	if label == "none" {
		return ""
	}
	if dev == nil || dev.Battery == nil {
		return "-"
	}
	b := dev.Battery
	switch label {
	case "percent":
		if b.Percent != nil {
			return percentText(req, *b.Percent)
		}
		return "-"
	case "volts":
		if b.Volts > 0 {
			return voltsText(req, b.Volts)
		}
		return "-"
	}
	if v := batteryValue(req, b); v != "" {
		return v
	}
	return "-"
}

func percentText(req *plugin.Request, percent float64) string {
	percent = max(0, min(100, percent))
	if req.Lang() == "de" {
		return fmt.Sprintf("%.0f %%", percent)
	}
	return fmt.Sprintf("%.0f%%", percent)
}

func voltsText(req *plugin.Request, volts float64) string {
	s := fmt.Sprintf("%.2f", volts)
	if req.Lang() == "de" {
		s = strings.ReplaceAll(s, ".", ",")
	}
	return s + " V"
}

// seenText compacts the time since the last contact: now, 5m, 2h or 3d.
func seenText(req *plugin.Request, seconds int64) string {
	switch {
	case seconds < 0:
		return ""
	case seconds < 60:
		return req.T("jetzt", "now")
	case seconds < 3600:
		return fmt.Sprintf("%dm", seconds/60)
	case seconds < 86400:
		return fmt.Sprintf("%dh", seconds/3600)
	}
	return fmt.Sprintf("%dd", seconds/86400)
}

func runeLen(s string) int { return len([]rune(s)) }

// battery draws the battery widget: an icon with the charge beside or below it.
func (Plugin) battery(req *plugin.Request, w plugin.WidgetRequest, img *image.Paletted) error {
	a := w.Arg()
	b := img.Rect.Inset(w.Layout.PaddingPx)
	if b.Empty() {
		return plugin.TooSmall(w)
	}
	dev := statusDevice(req, a.String("device", ""))
	var status *plugin.BatteryStatus
	if dev != nil {
		status = dev.Battery
	}
	icon := batteryIcon(status)
	text := batteryText(req, dev, a.String("label", "auto"))
	al := align(a.String("align", "center"), render.Center)
	var bl batteryBlock
	if icon == "" {
		if text == "" {
			return plugin.TooSmall(w)
		}
		bl = valueOnly(b, text, al)
	} else {
		bl = layoutBattery(b, text, al, req.TextPx(w))
	}
	if bl.icon.Empty() && bl.text == "" {
		return plugin.TooSmall(w)
	}
	if !bl.icon.Empty() && icon != "" {
		shopicons.DrawRotated(img, icon, bl.icon, color.Black)
	}
	if bl.text != "" {
		render.Text(img, bl.text, bl.x, bl.baseline, render.Style{Size: bl.size, Shrink: true},
			bl.maxW, color.Black, bl.align)
	}
	return nil
}

// batteryBlock is the placement of the icon and the value in one cell.
type batteryBlock struct {
	icon     image.Rectangle // empty when the cell has no room for the icon
	text     string          // empty when the cell has no room for the value
	size     float64         // font size of the value
	x        int             // anchor of the value
	baseline int
	maxW     int
	align    render.Align
}

// layoutBattery places the icon and the value in the padded cell b. The value
// sits beside the icon in a wide cell and below it in a square or tall one.
// The icon follows the cell height and never grows beyond it. The value takes
// its size from the icon, shrinks before the icon is dropped, and wins the
// cell when both do not fit (ADR 0121).
func layoutBattery(b image.Rectangle, text string, al render.Align, body float64) batteryBlock {
	if b.Empty() {
		return batteryBlock{}
	}
	w, h := b.Dx(), float64(b.Dy())
	gap := max(bodyPx(body, minGapShare), int(h/10))
	if text == "" {
		// The icon alone keeps its normal size and does not stretch to the
		// cell width.
		iconH := h
		iconW := int(iconH * 2)
		if iconW > w {
			iconW, iconH = w, float64(w)/2
		}
		if iconW < bodyPx(body, iconWidthShare) || int(iconH) < bodyPx(body, iconHeightShare) {
			return batteryBlock{}
		}
		return batteryBlock{icon: iconRect(b, iconW, int(iconH), offsetX(b, iconW, al), (b.Dy()-int(iconH))/2)}
	}
	if w < 3*b.Dy() {
		// Square or tall cell: the icon on top, the value below.
		iconH := (h - float64(gap)) * 3 / 5
		iconW := int(iconH * 2)
		if iconW > w {
			iconW, iconH = w, float64(w)/2
		}
		if iconW < bodyPx(body, iconWidthShare) || int(iconH) < bodyPx(body, iconHeightShare) {
			return valueOnly(b, text, al)
		}
		top := b.Min.Y + int(iconH) + gap
		valueH := float64(b.Max.Y - top)
		size := max(render.MinSize, valueH*0.85)
		return batteryBlock{
			icon:     iconRect(b, iconW, int(iconH), offsetX(b, iconW, al), 0),
			text:     text,
			size:     size,
			x:        anchorX(b, al),
			baseline: top + int(valueH/2+size*0.36),
			maxW:     w,
			align:    al,
		}
	}
	// Wide cell: the icon on the left, the value on its right.
	iconH := h
	iconW := int(iconH * 2)
	size := iconH * 0.8
	avail := w - iconW - gap
	if avail < render.Measure(text, render.MinSize, false) {
		return valueOnly(b, text, al)
	}
	size = fitSize(text, size, avail)
	textW := render.Measure(text, size, false)
	total := iconW + gap + textW
	x := b.Min.X + (w-total)/2
	switch al {
	case render.Left:
		x = b.Min.X
	case render.Right:
		x = b.Max.X - total
	}
	return batteryBlock{
		icon:     iconRect(b, iconW, int(iconH), x-b.Min.X, 0),
		text:     text,
		size:     size,
		x:        x + iconW + gap,
		baseline: b.Min.Y + b.Dy()/2 + int(size*0.36),
		maxW:     b.Max.X - (x + iconW + gap),
		align:    render.Left,
	}
}

// valueOnly keeps the value and leaves the icon out.
func valueOnly(b image.Rectangle, text string, al render.Align) batteryBlock {
	size := max(render.MinSize, float64(b.Dy())*0.8)
	return batteryBlock{
		text:     text,
		size:     size,
		x:        anchorX(b, al),
		baseline: b.Min.Y + b.Dy()/2 + int(size*0.36),
		maxW:     b.Dx(),
		align:    al,
	}
}

// iconRect places an icon of iconW by iconH pixels in the padded cell b at
// the given offset from the cell's top left corner.
func iconRect(b image.Rectangle, iconW, iconH, dx, dy int) image.Rectangle {
	x, y := b.Min.X+dx, b.Min.Y+dy
	return image.Rect(x, y, x+iconW, y+iconH)
}

// offsetX is the left offset of a block of width w in b for an alignment.
func offsetX(b image.Rectangle, w int, al render.Align) int {
	switch al {
	case render.Center:
		return (b.Dx() - w) / 2
	case render.Right:
		return b.Dx() - w
	}
	return 0
}

// anchorX is the text anchor of an alignment in b.
func anchorX(b image.Rectangle, al render.Align) int {
	switch al {
	case render.Center:
		return b.Min.X + b.Dx()/2
	case render.Right:
		return b.Max.X
	}
	return b.Min.X
}

// capHeight is the height of a capital letter at size. The status bar centres
// its battery icon on the text middle, so the icon matches the date on every
// display.
func capHeight(size float64) float64 {
	m := render.Face(size, false).Metrics()
	if m.CapHeight <= 0 {
		return size * 0.7
	}
	return float64(m.CapHeight) / 64
}

// fitSize reduces size by single pixels until s fits maxW, but not below
// render.MinSize; render.Text shrinks by the same rule.
func fitSize(s string, size float64, maxW int) float64 {
	for size > render.MinSize && render.Measure(s, size, false) > maxW {
		size--
	}
	return size
}

// deviceStatus draws one row per device: the name on the left, battery,
// runtime and the last contact on the right.
func (Plugin) deviceStatus(req *plugin.Request, w plugin.WidgetRequest, img *image.Paletted) error {
	a := w.Arg()
	b := img.Rect.Inset(w.Layout.PaddingPx)
	if b.Empty() {
		return plugin.TooSmall(w)
	}
	body := req.TextPx(w)
	devices := statusDevices(req, a)
	if len(devices) == 0 {
		cellNotice(req, w, b, img, noDeviceText(req))
		return nil
	}
	// Fewer rows than devices are possible in a short cell; the stalest rows
	// stay at the top.
	maxRows := statusRows(body, b.Dy())
	if len(devices) > maxRows {
		devices = devices[:maxRows]
	}
	rowH := b.Dy() / len(devices)
	size := min(body, float64(rowH)*0.6)
	if size < render.MinSize {
		size = render.MinSize
	}
	for i, d := range devices {
		left, right := statusBarImage(req, d, a)
		baseline := b.Min.Y + i*rowH + rowH/2 + int(size*0.36)
		leftW := b.Dx() * 45 / 100
		render.Text(img, left, b.Min.X, baseline, render.Style{Size: size, Bold: true, Shrink: true},
			leftW, color.Black, render.Left)
		if right != "" {
			render.Text(img, right, b.Max.X, baseline, render.Style{Size: size, Shrink: true},
				b.Dx()-leftW, color.Black, render.Right)
		}
	}
	return nil
}

// statusRows caps the rows of device-status by the body text: 12 px per row at
// body 16, so the same cell keeps the same number of rows at 100 % and 200 %
// (ADR 0208).
func statusRows(body float64, innerHeight int) int {
	return max(1, innerHeight/bodyPx(body, statusRowShare))
}

// batteryFullCharge is the fraction that shows the full icon. The value rounds
// to 100 % from 99.5 %, so the charge icon goes when the page says 100 %.
const batteryFullCharge = 0.995

// batteryIcon returns the Shopicons icon for a device battery. A missing
// reading draws no icon; while charging below 100 % the charge icon stands in
// for the level (ADR 0219).
func batteryIcon(status *plugin.BatteryStatus) string {
	if status == nil || status.Percent == nil {
		return ""
	}
	fraction := max(0, min(100, *status.Percent)) / 100
	if status.Charging && fraction < batteryFullCharge {
		return shopicons.Charge
	}
	return shopicons.BatteryLevel(fraction)
}
