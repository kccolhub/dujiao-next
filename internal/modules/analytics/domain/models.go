package domain

// Counter keeps one daily total for each event/target or audience dimension.
// Identifiers used to deduplicate events and visitors never enter these rows.
type Counter struct {
	Date     string `gorm:"primaryKey;size:10"`
	Metric   string `gorm:"primaryKey;size:32"`
	TargetID uint   `gorm:"primaryKey;autoIncrement:false"`
	Label    string `gorm:"primaryKey;size:255"`
	Total    int64  `gorm:"not null"`
}

func (Counter) TableName() string { return "analytics_counters" }

type Marker struct {
	Token string `gorm:"primaryKey;size:160"`
	Date  string `gorm:"index;size:10;not null"`
}

func (Marker) TableName() string { return "analytics_markers" }

// AdAccount fixes a single currency even when two initial imports race.
type AdAccount struct {
	ID       uint   `gorm:"primaryKey;autoIncrement:false"`
	Currency string `gorm:"size:3;not null"`
}

func (AdAccount) TableName() string { return "analytics_ad_accounts" }

type AdDay struct {
	Date          string `gorm:"primaryKey;size:10"`
	Impressions   int64  `gorm:"not null"`
	RevenueMicros int64  `gorm:"not null"`
}

func (AdDay) TableName() string { return "analytics_ad_days" }
