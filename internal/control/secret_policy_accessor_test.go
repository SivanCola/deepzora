package control

import (
	"testing"

	"github.com/SivanCola/deepzora/internal/secrets"
)

func TestControllerSecretPolicyAccessor(t *testing.T) {
	policy := &secrets.Policy{}
	ctrl := New(Options{SecretPolicy: policy})
	t.Cleanup(ctrl.Close)
	if got := ctrl.SecretPolicy(); got != policy {
		t.Fatalf("SecretPolicy() = %p, want %p", got, policy)
	}
	var nilCtrl *Controller
	if nilCtrl.SecretPolicy() != nil {
		t.Fatal("nil controller returned a secret policy")
	}
}
