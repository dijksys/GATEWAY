package auth

import "testing"

func TestTurnstileActions(t *testing.T) {
	cases := []struct {
		name string
		got  string
		want string
	}{
		{"login request", TurnstileActionLogin, "login"},
		{"register request", TurnstileActionRegister, "register"},
		{"login verify", TurnstileActionLoginVerify, "login_verify"},
		{"register verify", TurnstileActionRegisterVerify, "register_verify"},
	}

	seen := make(map[string]string, len(cases))
	for _, tc := range cases {
		if tc.got != tc.want {
			t.Errorf("%s action = %q, want %q", tc.name, tc.got, tc.want)
		}
		if prev, dup := seen[tc.got]; dup {
			t.Errorf("action %q duplicada entre %s y %s", tc.got, prev, tc.name)
		}
		seen[tc.got] = tc.name
	}
}

func TestVerifyInputsNormalizeTurnstileToken(t *testing.T) {
	login := LoginVerifyInput{
		Email:          "  USER@Example.com ",
		Code:           " 123456 ",
		TurnstileToken: "  tok-login  ",
	}
	login.Normalize()
	if login.Email != "user@example.com" || login.Code != "123456" || login.TurnstileToken != "tok-login" {
		t.Errorf("login normalizado = %+v", login)
	}
	if err := login.Validate(); err != nil {
		t.Errorf("login.Validate() error = %v", err)
	}

	register := RegisterVerifyInput{
		FullName:       "  Ana   García ",
		Email:          " ANA@Example.com ",
		Code:           " 654321 ",
		TurnstileToken: "  tok-register ",
	}
	register.Normalize()
	if register.FullName != "Ana García" || register.Email != "ana@example.com" || register.Code != "654321" || register.TurnstileToken != "tok-register" {
		t.Errorf("register normalizado = %+v", register)
	}
	if err := register.Validate(); err != nil {
		t.Errorf("register.Validate() error = %v", err)
	}

	invalid := LoginVerifyInput{Email: "user@example.com", Code: "12ab"}
	if err := invalid.Validate(); err == nil {
		t.Error("Validate() con código inválido debería fallar")
	}
}
