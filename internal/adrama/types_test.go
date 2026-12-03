package adrama

import (
	"encoding/json"
	"testing"

	"doramaw/internal/models"
)

// The server returns related releases in two shapes: "similar" items wrap the
// release into {"release":{…}}, "connected" items are the release itself.
func TestRelatedReleaseShapes(t *testing.T) {
	const payload = `{
		"connected": [
			{"id":62860,"kind":1,"titles":{"ru":"Меня зовут Чжао Уди","en":"My Name is Zhao Wu Di"},"poster":"p.jpg"},
			{"id":66195,"kind":1,"titles":{"ru":"Меня зовут Чжао У Ди 2","en":"Starting Over"}}
		],
		"similar": [
			{"id":71155,"agree":2,"my_vote":null,"release":{"id":62860,"kind":1,"titles":{"ru":"Меня зовут Чжао Уди","en":"My Name is Zhao Wu Di"},"poster":"p.jpg"}}
		]
	}`
	var got struct {
		Connected []RelatedRelease `json:"connected"`
		Similar   []RelatedRelease `json:"similar"`
	}
	if err := json.Unmarshal([]byte(payload), &got); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if len(got.Connected) != 2 {
		t.Fatalf("connected: %d", len(got.Connected))
	}
	flat := got.Connected[0].Release
	if flat.ID != 62860 || flat.Titles.Ru != "Меня зовут Чжао Уди" {
		t.Fatalf("плоский элемент разобран как %+v", flat)
	}
	wrapped := got.Similar[0].Release
	if wrapped.ID != 62860 || wrapped.Titles.Ru != "Меня зовут Чжао Уди" {
		t.Fatalf("обёрнутый элемент разобран как %+v", wrapped)
	}
}

func TestAppendRelated(t *testing.T) {
	const self = 66195
	var list []models.Title
	list = appendRelated(list, ReleaseBrief{ID: 62860, Titles: Titles{Ru: "Чжао Уди"}}, self)
	list = appendRelated(list, ReleaseBrief{ID: 62860, Titles: Titles{Ru: "Чжао Уди"}}, self)
	list = appendRelated(list, ReleaseBrief{ID: self, Titles: Titles{Ru: "Сам"}}, self)
	list = appendRelated(list, ReleaseBrief{ID: 0}, self)
	if len(list) != 1 {
		t.Fatalf("в списке %d элементов: %+v", len(list), list)
	}
	if list[0].ID != "62860" {
		t.Fatalf("id=%q", list[0].ID)
	}
}
