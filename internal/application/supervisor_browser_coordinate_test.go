package application

import (
	"math"
	"testing"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/browserruntime"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/llm"
)

func TestSupervisorBrowserScreenshotPointMapping(t *testing.T) {
	view := browserruntime.AgentBrowserViewport{Width: 1440, Height: 1000}
	image := llm.ImagePart{Width: 1084, Height: 753}
	mapping := screenshotPointMapping(&view, 23, 1084, 753, image)
	if mapping == nil || mapping.Viewport != view || mapping.DocumentEpoch != 23 ||
		math.Abs(mapping.MultiplierX*542-720) > 1e-8 || math.Abs(mapping.MultiplierY*376.5-500) > 1e-8 {
		t.Fatalf("incorrect CSS coordinates for scaled screenshot: %+v", mapping)
	}
	for _, invalid := range []*screenshotCoordinates{
		screenshotPointMapping(nil, 23, 1084, 753, image),
		screenshotPointMapping(&view, 0, 1084, 753, image),
		screenshotPointMapping(&view, 23, 1084, 754, image),
		screenshotPointMapping(&view, 23, 0, 0, llm.ImagePart{}),
		screenshotPointMapping(&browserruntime.AgentBrowserViewport{Width: 1084, Height: 753}, 23, 1084, 753, image),
		screenshotPointMapping(&browserruntime.AgentBrowserViewport{Width: 16385, Height: 753}, 23, 1084, 753, image),
	} {
		if invalid != nil {
			t.Fatalf("misleading or redundant mapping: %+v", invalid)
		}
	}
}
