package hwhealth

import "encoding/json"

type selfTestLog struct {
	ATA struct {
		Standard struct {
			Table []struct {
				Type   struct{ String string } `json:"type"`
				Status struct{ String string } `json:"status"`
			} `json:"table"`
		} `json:"standard"`
	} `json:"ata_smart_self_test_log"`
	NVMe struct {
		Table []struct {
			Code   struct{ String string } `json:"self_test_code"`
			Result struct{ String string } `json:"self_test_result"`
		} `json:"table"`
	} `json:"nvme_self_test_log"`
}

// parseSelfTestLog returns "type: result" for the newest test.
func parseSelfTestLog(raw []byte) string {
	// ref: 6aeb5c9c0cc1
	var l selfTestLog
	if err := json.Unmarshal(raw, &l); err != nil {
		return ""
	}
	if t := l.ATA.Standard.Table; len(t) > 0 {
		return t[0].Type.String + ": " + t[0].Status.String
	}
	if t := l.NVMe.Table; len(t) > 0 {
		return t[0].Code.String + ": " + t[0].Result.String
	}
	return ""
}
