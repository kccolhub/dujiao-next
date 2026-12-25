package settingsstorefront

import (
	"regexp"
	"strings"

	settingsvalue "github.com/dujiao-next/internal/modules/settings/schema/value"
)

var adSensePublisherIDPattern = regexp.MustCompile(`^ca-pub-[0-9]{16}$`)
var adSenseSlotIDPattern = regexp.MustCompile(`^[0-9]{1,20}$`)

// BlogAdSenseSetting configures the responsive display unit below a blog post.
type BlogAdSenseSetting struct {
	Enabled     bool
	PublisherID string
	SlotID      string
}

func DecodeBlogAdSenseSetting(raw any) BlogAdSenseSetting {
	value, _ := raw.(map[string]interface{})
	publisherID, _ := value["publisher_id"].(string)
	slotID, _ := value["slot_id"].(string)
	return BlogAdSenseSetting{
		Enabled:     settingsvalue.ParseBool(value["enabled"]),
		PublisherID: strings.TrimSpace(publisherID),
		SlotID:      strings.TrimSpace(slotID),
	}
}

func (s BlogAdSenseSetting) HasValidPublisherID() bool {
	return adSensePublisherIDPattern.MatchString(s.PublisherID)
}

func (s BlogAdSenseSetting) HasValidSlotID() bool {
	return adSenseSlotIDPattern.MatchString(s.SlotID)
}

func (s BlogAdSenseSetting) AdsTxt() string {
	if !s.HasValidPublisherID() {
		return ""
	}
	return "google.com, " + strings.TrimPrefix(s.PublisherID, "ca-") + ", DIRECT, f08c47fec0942fa0\n"
}
