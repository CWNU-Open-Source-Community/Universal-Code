package desktop

import (
	"errors"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/application"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/chatgptauth"
)

func openChatGPTBrowser(target string) error {
	if target != chatgptauth.UsageURL && !application.ValidChatGPTStartURL(target) {
		return errors.New("invalid ChatGPT browser target")
	}
	return launchChatGPTBrowser(target)
}
