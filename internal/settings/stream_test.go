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
	for _, days := range []string{"0", "1", "3", "4", "7", "9", "3650"} {
		if _, err := Parse([]string{"-retention-days", days}, empty); err == nil {
			t.Errorf("accepted retention %s", days)
		}
	}
}

// A service set up with the 5 days of 1.5.1 or the 6 of 1.5.2 still starts,
// with the 8 days that the day-by-day rankings now need.
func TestOlderLongerRetentionsBecomeEight(t *testing.T) {
	for _, v := range []string{"5", "6", "8"} {
		c, err := Parse([]string{"-retention-days", v}, func(string) string { return "" })
		if err != nil || c.RetentionDays != 8 {
			t.Errorf("retention-days %s: %d, %v", v, c.RetentionDays, err)
		}
	}
}
