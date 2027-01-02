package httpapi

import (
	"errors"
	"net/http"
	"testing"

	"tzpythoncenter/internal/service"
)

func TestSelfUnbindRoom(t *testing.T) {
	env := setup(t)
	if _, err := env.svc.CreateSchool("测试学校"); err != nil {
		t.Fatal(err)
	}
	tk, err := env.svc.CreateToken("测试学校", "1号机房", "", "")
	if err != nil {
		t.Fatal(err)
	}
	bind, err := env.svc.BindRoom(service.BindInput{School: "测试学校", RoomName: "1号机房", RoomID: tk.RoomID, ClientName: "pc", Remark: "张老师"})
	if err != nil || bind.Token == "" {
		t.Fatalf("bind = %+v err=%v", bind, err)
	}
	// 凭据不匹配不能解除
	if err := env.svc.SelfUnbindRoom(tk.RoomID, "wrong-token"); err == nil {
		t.Fatalf("wrong token should fail")
	}
	if err := env.svc.SelfUnbindRoom(tk.RoomID, bind.Token); err != nil {
		t.Fatal(err)
	}
	list, err := env.svc.ListTokens()
	if err != nil || len(list) != 1 || list[0].Bound {
		t.Fatalf("token should be unbound after self unbind: %+v err=%v", list, err)
	}
	// 解除后可重新绑定
	if _, err := env.svc.BindRoom(service.BindInput{School: "测试学校", RoomName: "1号机房", RoomID: tk.RoomID, ClientName: "pc", Remark: "张老师"}); err != nil {
		t.Fatalf("rebind after self unbind should succeed: %v", err)
	}
}

func TestSelfUnbindRoomStaleTokenDoesNotRevokeNewBinding(t *testing.T) {
	env := setup(t)
	if _, err := env.svc.CreateSchool("测试学校"); err != nil {
		t.Fatal(err)
	}
	tk, err := env.svc.CreateToken("测试学校", "1号机房", "", "")
	if err != nil {
		t.Fatal(err)
	}
	bind := service.BindInput{School: "测试学校", RoomName: "1号机房", RoomID: tk.RoomID, ClientName: "pc", Remark: "张老师"}
	first, err := env.svc.BindRoom(bind)
	if err != nil || first.Token == "" {
		t.Fatalf("first bind = %+v err=%v", first, err)
	}
	// 管理员解除绑定后教师机重新绑定
	if err := env.svc.UnbindRoom(tk.ID, "admin"); err != nil {
		t.Fatal(err)
	}
	second, err := env.svc.BindRoom(bind)
	if err != nil || second.Token == "" || second.Token == first.Token {
		t.Fatalf("rebind = %+v err=%v", second, err)
	}
	// 旧令牌的自助解绑请求不能作废新绑定
	err = env.svc.SelfUnbindRoom(tk.RoomID, first.Token)
	var he *service.HTTPError
	if !errors.As(err, &he) || he.Status != http.StatusUnauthorized {
		t.Fatalf("stale self unbind err=%v, want 401", err)
	}
	list, err := env.svc.ListTokens()
	if err != nil || len(list) != 1 || !list[0].Bound {
		t.Fatalf("new binding should remain: %+v err=%v", list, err)
	}
	// 当前令牌仍可正常自助解绑
	if err := env.svc.SelfUnbindRoom(tk.RoomID, second.Token); err != nil {
		t.Fatalf("current token self unbind: %v", err)
	}
}
