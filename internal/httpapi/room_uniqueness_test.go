package httpapi

import (
	"net/http"
	"strings"
	"testing"
)

func TestRoomUniqueness(t *testing.T) {
	env := setup(t)
	env.login()
	env.createSchool("测试学校")
	env.createSchool("另一学校")

	st, out := env.adminJSON("POST", "/api/admin/tokens", map[string]string{
		"school": "测试学校", "room_name": "1号机房", "room_id": "room-a",
	})
	if st != http.StatusOK {
		t.Fatalf("create first room status=%d out=%v", st, out)
	}
	firstID := itoa(int(out["data"].(map[string]any)["id"].(float64)))

	// 同校同名机房不能重复创建
	st, out = env.adminJSON("POST", "/api/admin/tokens", map[string]string{
		"school": "测试学校", "room_name": "1号机房",
	})
	if st != http.StatusBadRequest || !strings.Contains(out["message"].(string), "同名机房") {
		t.Fatalf("duplicate school room status=%d out=%v, want 400", st, out)
	}
	// 机房 ID 不能重复
	st, out = env.adminJSON("POST", "/api/admin/tokens", map[string]string{
		"school": "测试学校", "room_name": "2号机房", "room_id": "room-a",
	})
	if st != http.StatusBadRequest || !strings.Contains(out["message"].(string), "机房 ID 已存在") {
		t.Fatalf("duplicate room id status=%d out=%v, want 400", st, out)
	}
	// 不同学校可以使用同名机房
	if st, out = env.adminJSON("POST", "/api/admin/tokens", map[string]string{
		"school": "另一学校", "room_name": "1号机房",
	}); st != http.StatusOK {
		t.Fatalf("same room name in another school status=%d out=%v", st, out)
	}
	// 先创建 2 号机房，再把 1 号机房改名撞上它
	if st, out = env.adminJSON("POST", "/api/admin/tokens", map[string]string{
		"school": "测试学校", "room_name": "2号机房",
	}); st != http.StatusOK {
		t.Fatalf("create second room status=%d out=%v", st, out)
	}
	st, out = env.adminJSON("PUT", "/api/admin/tokens/"+firstID, map[string]string{
		"school": "测试学校", "room_name": "2号机房",
	})
	if st != http.StatusBadRequest || !strings.Contains(out["message"].(string), "同名机房") {
		t.Fatalf("rename to existing room status=%d out=%v, want 400", st, out)
	}
	// 改成自身当前名称不算重复
	if st, out = env.adminJSON("PUT", "/api/admin/tokens/"+firstID, map[string]string{
		"school": "测试学校", "room_name": "1号机房",
	}); st != http.StatusOK {
		t.Fatalf("rename to own room name status=%d out=%v", st, out)
	}
}
