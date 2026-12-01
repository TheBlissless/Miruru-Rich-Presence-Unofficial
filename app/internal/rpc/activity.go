package rpc

import "time"

// Activity is the payload the browser extension POSTs to /activity.
// startTimestamp / endTimestamp are Unix epoch milliseconds. When both are
// set on a watching activity, Discord renders the media line with elapsed
// and remaining episode time.
type Activity struct {
	Clear             bool   `json:"clear"`
	Type              int    `json:"type,omitempty"`
	Details           string `json:"details,omitempty"`
	State             string `json:"state,omitempty"`
	LargeImageKey     string `json:"largeImageKey,omitempty"`
	LargeImageText    string `json:"largeImageText,omitempty"`
	StartTimestamp    int64  `json:"startTimestamp,omitempty"`
	EndTimestamp      int64  `json:"endTimestamp,omitempty"`
	StatusDisplayType int    `json:"statusDisplayType,omitempty"`
}

// wireActivity is the activity object of the Discord SET_ACTIVITY command.
type wireActivity struct {
	Type              int         `json:"type"`
	CreatedAt         int64       `json:"created_at"`
	Instance          bool        `json:"instance"`
	Details           string      `json:"details,omitempty"`
	State             string      `json:"state,omitempty"`
	Timestamps        *wireTS     `json:"timestamps,omitempty"`
	Assets            *wireAssets `json:"assets,omitempty"`
	StatusDisplayType int         `json:"status_display_type,omitempty"`
}

type wireTS struct {
	Start int64 `json:"start,omitempty"`
	End   int64 `json:"end,omitempty"`
}

type wireAssets struct {
	LargeImage string `json:"large_image,omitempty"`
	LargeText  string `json:"large_text,omitempty"`
}

// toWire converts an extension payload into the Discord wire activity.
// A nil activity (or clear=true) maps to a nil wire activity, which clears
// the presence when sent through SET_ACTIVITY.
func (a *Activity) toWire() *wireActivity {
	if a == nil || a.Clear {
		return nil
	}
	w := &wireActivity{
		Type:              a.Type,
		CreatedAt:         time.Now().UnixMilli(),
		Instance:          false,
		Details:           a.Details,
		State:             a.State,
		StatusDisplayType: a.StatusDisplayType,
	}
	if a.StartTimestamp > 0 || a.EndTimestamp > 0 {
		w.Timestamps = &wireTS{Start: a.StartTimestamp, End: a.EndTimestamp}
	}
	if a.LargeImageKey != "" || a.LargeImageText != "" {
		w.Assets = &wireAssets{LargeImage: a.LargeImageKey, LargeText: a.LargeImageText}
	}
	return w
}
