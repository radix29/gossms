package activity

import (
	"strings"
	"testing"
)

func TestWaitAdviceForPrefersTheNameThenTheLongestFamily(t *testing.T) {
	for wait, key := range map[string]string{
		"lck_m_x":                   "LCK_M_*",
		"LCK_M_SCH_M":               "LCK_M_SCH_M",
		"PAGEIOLATCH_SH":            "PAGEIOLATCH_*",
		"PREEMPTIVE_OS_GETADDRINFO": "PREEMPTIVE_OS_*",
		"HTBUILD":                   "HTBUILD*",
		"HTBUILD_AGG":               "HTBUILD*",

		"INSTANCE_LOG_RATE_GOVERNOR":      "LOG_RATE_GOVERNOR",
		"HADR_THROTTLE_LOG_RATE_GOVERNOR": "LOG_RATE_GOVERNOR",
		"HADR_THROTTLE_LOG_RATE_LOG_SIZE": "HADR_THROTTLE_LOG_RATE_*",
	} {
		if got, ok := WaitAdviceFor(wait); !ok || got != waitAdvice[key] {
			t.Errorf("%s = %+v, want the advice of %s", wait, got, key)
		}
	}
	for _, wait := range []string{"SOMETHING_BRAND_NEW", "HTTP_STORAGE_CONNECTION"} {
		if a, ok := WaitAdviceFor(wait); ok {
			t.Errorf("%s, which has no advice, got %+v", wait, a)
		}
	}
}

// Advice on a wait the monitor leaves out is never shown.
func TestWaitAdviceIsCompleteAndReachable(t *testing.T) {
	for key, a := range waitAdvice {
		if a.Meaning == "" || a.Check == "" {
			t.Errorf("%s lacks a meaning or a check", key)
		}
		if IsBenignWait(strings.TrimSuffix(key, "*")) {
			t.Errorf("%s is left out as benign, so its advice is dead", key)
		}
	}
}
