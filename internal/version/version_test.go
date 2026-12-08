package version

import "testing"

func TestDisplay(t *testing.T) {
	original := Version
	t.Cleanup(func() { Version = original })

	tests := []struct {
		name    string
		version string
		want    string
	}{
		{name: "默认开发版", version: "dev", want: "dev"},
		{name: "注入版本", version: "v0.7.1", want: "v0.7.1"},
		{name: "去首尾空白", version: "  v0.7.1-test \n", want: "v0.7.1-test"},
		{name: "空值回退", version: "", want: "dev"},
		{name: "空白回退", version: " \t\n", want: "dev"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			Version = tt.version
			if got := Display(); got != tt.want {
				t.Fatalf("Display() = %q, want %q", got, tt.want)
			}
		})
	}
}
