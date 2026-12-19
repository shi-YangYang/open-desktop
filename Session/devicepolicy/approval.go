package devicepolicy

import "time"

// New hosts opt in explicitly. An old host's fixed grant must never start
// sliding merely because the relay was upgraded.
const (
	RollingApprovalHeader = "X-Spark-Rolling-Approval"
	ApprovalWindow        = 24 * time.Hour
)
