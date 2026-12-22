package devicepolicy

import "time"

// New hosts opt in explicitly. An old host's fixed grant must never start
// sliding merely because the relay was upgraded.
const (
	RollingApprovalHeader = "X-Spark-Rolling-Approval"
	ShareListHeader       = "X-Open-Desktop-Shares"
	// Only an explicitly shared computer using the new policy accepts account claims.
	AccountShareHeader = "X-Open-Desktop-Account-Share"
	DesktopStateHeader = "X-Spark-Desktop-State"
	DesktopLocked      = "locked"
	DesktopResumed     = "resumed"
	ApprovalWindow     = 24 * time.Hour
)
