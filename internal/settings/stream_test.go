package settings

import "testing"

func TestNoIdentityParameters(t *testing.T) {
	empty := func(string) string { return "" }
	for _, args := range [][]string{{"-agent", "192.0.2.1"}, {"-sub-agent", "100000"}} {
		if _, err := Parse(args, empty); err == nil {
			t.Errorf("removed identity parameter accepted: %v", args)
		}
	}
	env := map[string]string{"VYOS_SFLOW_AGENT": "invalid-old-value", "VYOS_SFLOW_SUB_AGENT": "invalid-old-value", "VYOS_SFLOW_DATA": "/config/existing", "VYOS_SFLOW_ACCEPT_48H_RETENTION": "true"}
	c, err := Parse(nil, func(k string) string { return env[k] })
	if err != nil || c.Data != "/config/existing" || !c.Accept48hRetention {
		t.Fatalf("legacy environment: %+v %v", c, err)
	}
	for _, days := range []string{"0", "1", "8", "9", "3650"} {
		if _, err := Parse([]string{"-retention-days", days}, empty); err == nil {
			t.Errorf("accepted retention %s", days)
		}
	}
}

// retention-days is any whole number of days from 2 to 7, from the flag or
// from the environment; the 5 of 1.5.1 and the 6 of 1.5.2 are among them.
// A day that far back needs one more day of hourly totals.
func TestRetentionDaysIsAnyFromTwoToSeven(t *testing.T) {
	for n := 2; n <= 7; n++ {
		v := string(rune('0' + n))
		byFlag, err := Parse([]string{"-retention-days", v}, func(string) string { return "" })
		if err != nil || byFlag.RetentionDays != n {
			t.Errorf("flag %s: %d, %v", v, byFlag.RetentionDays, err)
		}
		byEnv, err := Parse(nil, func(k string) string {
			if k == "VYOS_SFLOW_RETENTION_DAYS" {
				return v
			}
			return ""
		})
		if err != nil || byEnv.RetentionDays != n {
			t.Errorf("environment %s: %d, %v", v, byEnv.RetentionDays, err)
		}
		want := n + 1
		if n == 2 {
			want = 2
		}
		if byFlag.RollupDays() != want {
			t.Errorf("%d days back keeps %d days of totals, want %d", n, byFlag.RollupDays(), want)
		}
	}
}
