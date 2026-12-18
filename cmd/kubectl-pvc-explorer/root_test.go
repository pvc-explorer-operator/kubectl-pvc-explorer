package kubectl_pvc_explorer

import "testing"

func TestTimeoutPersistentFlag(t *testing.T) {
	f := rootCmd.PersistentFlags().Lookup("timeout")
	if f == nil {
		t.Fatal("expected --timeout persistent flag on root command")
	}
	if f.DefValue != "0s" {
		t.Fatalf("expected default timeout 0s, got %q", f.DefValue)
	}
}
