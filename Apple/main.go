//go:build darwin

// Thin C ABI for Swift. Handles keep Go pointers out of C-owned memory.
package main

/*
#include <stdint.h>
#include <stdlib.h>
typedef struct { char *value; char *error; } SparkUpdateResult;
typedef struct { uintptr_t handle; char *error; } SparkResult;
typedef struct { char *kind; char *body; void *data; int count; } SparkEvent;
typedef struct { int bitrate; int wantsFrame; int keyframe; } SparkBudget;
*/
import "C"
import (
	"encoding/json"
	"errors"
	"runtime/cgo"
	"spark-sharkode/Session"
	"unsafe"
)

func main()                              {}
func lookup(n C.uintptr_t) *session.Link { return cgo.Handle(n).Value().(*session.Link) }
func result(l *session.Link, err error) C.SparkResult {
	if err != nil {
		return C.SparkResult{error: C.CString(err.Error())}
	}
	return C.SparkResult{handle: C.uintptr_t(cgo.NewHandle(l))}
}

var account = session.NewAccount()

//export SparkRelay
func SparkRelay() *C.char { return C.CString(session.BundledRelay()) }

//export SparkAccount
func SparkAccount(action, input *C.char) *C.char {
	return C.CString(account.Action(C.GoString(action), C.GoString(input)))
}

//export SparkHost
func SparkHost(address, key *C.char) C.SparkResult {
	return result(account.OpenHost(C.GoString(address), C.GoString(key)))
}

//export SparkNumberViewer
func SparkNumberViewer(number, password *C.char) C.SparkResult {
	return result(account.OpenNumber(C.GoString(number), C.GoString(password)))
}

//export SparkViewer
func SparkViewer(link *C.char) C.SparkResult {
	return result(account.OpenViewer(C.GoString(link)))
}

func message(err error) *C.char {
	if err != nil {
		return C.CString(err.Error())
	}
	return nil
}

//export SparkAllows
func SparkAllows(n C.uintptr_t, feature *C.char) C.int {
	if lookup(n).Allows(C.GoString(feature)) {
		return 1
	}
	return 0
}

//export SparkBind
func SparkBind(n C.uintptr_t, name *C.char) *C.char {
	return message(account.BindDevice(lookup(n), C.GoString(name)))
}

//export SparkAllowReconnect
func SparkAllowReconnect(n C.uintptr_t) *C.char {
	return message(account.AllowReconnect(lookup(n), ""))
}

//export SparkDevices
func SparkDevices() C.SparkUpdateResult { return updateResult(account.Devices()) }

//export SparkDeviceCode
func SparkDeviceCode(id *C.char) C.SparkUpdateResult {
	return updateResult(account.DeviceCode(C.GoString(id)))
}

//export SparkClearApprovals
func SparkClearApprovals() { account.ClearApprovals() }

//export SparkManageDevice
func SparkManageDevice(op, id, request *C.char) *C.char {
	key := C.GoString(id)
	switch C.GoString(op) {
	case "edit":
		var note struct {
			Alias, Group string
			Favorite     bool
		}
		if err := json.Unmarshal([]byte(C.GoString(request)), &note); err != nil {
			return message(errors.New("无效的设备设置"))
		}
		return message(account.EditDevice(key, note.Alias, note.Group, note.Favorite))
	case "decline":
		_, err := account.AnswerDevice(key, C.GoString(request), false)
		return message(err)
	case "forget":
		return message(account.ForgetDevice(key))
	case "disconnect":
		return message(account.DisconnectDevice(key))
	}
	return message(errors.New("无效的设备操作"))
}

//export SparkAnswerDevice
func SparkAnswerDevice(id, request *C.char, automatic C.int) C.SparkResult {
	if automatic == 2 {
		return result(account.OpenVerified(C.GoString(id), C.GoString(request)))
	}
	if automatic == 1 {
		return result(account.OpenAuthorized(C.GoString(id), C.GoString(request)))
	}
	return result(account.AnswerDevice(C.GoString(id), C.GoString(request), true))
}

//export SparkDeviceRequest
func SparkDeviceRequest(id, code *C.char) C.SparkResult {
	c, err := account.RequestDeviceWithCode(C.GoString(id), C.GoString(code))
	if err != nil {
		return C.SparkResult{error: C.CString(err.Error())}
	}
	return C.SparkResult{handle: C.uintptr_t(cgo.NewHandle(c))}
}

func call(n C.uintptr_t) *session.DeviceCall { return cgo.Handle(n).Value().(*session.DeviceCall) }

//export SparkAwaitDevice
func SparkAwaitDevice(n C.uintptr_t) C.SparkResult { return result(call(n).AwaitConnection()) }

//export SparkCancelDevice
func SparkCancelDevice(n C.uintptr_t) { call(n).Cancel() }

//export SparkReleaseDevice
func SparkReleaseDevice(n C.uintptr_t) { call(n).Cancel(); cgo.Handle(n).Delete() }

func transfer(n C.uintptr_t) *session.FileTransfer {
	return cgo.Handle(n).Value().(*session.FileTransfer)
}

//export SparkNewTransfer
func SparkNewTransfer(n C.uintptr_t, cache *C.char) C.uintptr_t {
	t := lookup(n).NewFileTransfer(C.GoString(cache))
	if t == nil {
		return 0
	}
	return C.uintptr_t(cgo.NewHandle(t))
}

//export SparkFreeTransfer
func SparkFreeTransfer(n C.uintptr_t) {
	transfer(n).Close()
	cgo.Handle(n).Delete()
}

//export SparkTransferStatus
func SparkTransferStatus(n C.uintptr_t) *C.char { return C.CString(transfer(n).Status()) }

//export SparkStartFile
func SparkStartFile(n C.uintptr_t, name *C.char) C.SparkUpdateResult {
	return updateResult(transfer(n).Begin(C.GoString(name)))
}

//export SparkTransferAction
func SparkTransferAction(n C.uintptr_t, kind, value *C.char) *C.char {
	f := transfer(n)
	v := C.GoString(value)
	switch C.GoString(kind) {
	case "offer":
		return message(f.Offer(v))
	case "accept":
		return message(f.Accept(v))
	case "receive":
		f.Receive(v)
	case "save":
		f.Saved(v)
	case "cancel":
		f.Cancel(v)
	default:
		return message(errors.New("无效的文件操作"))
	}
	return nil
}

//export SparkStageFile
func SparkStageFile(n C.uintptr_t, id *C.char, raw unsafe.Pointer, count C.int) *C.char {
	if count <= 0 || count > 128<<10 || raw == nil {
		return message(errors.New("文件数据块过大"))
	}
	return message(transfer(n).AppendBytes(C.GoString(id), C.GoBytes(raw, count)))
}

//export SparkVerifiedFile
func SparkVerifiedFile(n C.uintptr_t, id *C.char, size C.int64_t) C.int {
	fd, err := transfer(n).VerifiedFile(C.GoString(id), int64(size))
	if err != nil {
		return -1
	}
	return C.int(fd)
}

//export SparkInvite
func SparkInvite(n C.uintptr_t) *C.char { return C.CString(lookup(n).Invite()) }

//export SparkInviteSeconds
func SparkInviteSeconds(n C.uintptr_t) C.int {
	return C.int(lookup(n).InviteSeconds())
}

//export SparkNext
func SparkNext(n C.uintptr_t) C.SparkEvent {
	link := lookup(n)
	e := link.Next()
	if e == nil {
		return C.SparkEvent{}
	}
	if e.Kind == "connected" {
		e.Body = link.PairingID()
	}
	v := C.SparkEvent{kind: C.CString(e.Kind), body: C.CString(e.Body), count: C.int(len(e.Data))}
	if len(e.Data) > 0 {
		v.data = C.CBytes(e.Data)
	}
	return v
}

//export SparkSend
func SparkSend(n C.uintptr_t, kind, body *C.char, p unsafe.Pointer, count C.int) *C.char {
	if err := lookup(n).Send(C.GoString(kind), C.GoString(body), C.GoBytes(p, count)); err != nil {
		return C.CString(err.Error())
	}
	return nil
}

//export SparkReadBudget
func SparkReadBudget(n C.uintptr_t) C.SparkBudget {
	l := lookup(n)
	v := C.SparkBudget{bitrate: C.int(l.Bitrate())}
	if l.WantsFrame() {
		v.wantsFrame = 1
	}
	if l.NeedsKeyframe() {
		v.keyframe = 1
	}
	return v
}

//export SparkWaitForFrame
func SparkWaitForFrame(n C.uintptr_t) C.int {
	if lookup(n).WaitForFrame(32) {
		return 1
	}
	return 0
}

//export SparkClose
func SparkClose(n C.uintptr_t) { lookup(n).Close() }

//export SparkRelease
func SparkRelease(n C.uintptr_t) { lookup(n).Close(); cgo.Handle(n).Delete() }

func updateResult(value string, err error) C.SparkUpdateResult {
	if err != nil {
		return C.SparkUpdateResult{error: C.CString(err.Error())}
	}
	return C.SparkUpdateResult{value: C.CString(value)}
}

//export SparkCheckUpdate
func SparkCheckUpdate() C.SparkUpdateResult {
	return updateResult(account.CheckUpdate())
}

//export SparkCreateDownload
func SparkCreateDownload() C.SparkResult {
	task, err := account.NewDownload()
	if err != nil {
		return C.SparkResult{error: C.CString(err.Error())}
	}
	return C.SparkResult{handle: C.uintptr_t(cgo.NewHandle(task))}
}
func downloadTask(n C.uintptr_t) *session.DownloadTask {
	return cgo.Handle(n).Value().(*session.DownloadTask)
}

//export SparkDownloadPackage
func SparkDownloadPackage(n C.uintptr_t, manifest, dir *C.char) C.SparkUpdateResult {
	return updateResult(downloadTask(n).Start(C.GoString(manifest), C.GoString(dir)))
}

//export SparkDownloadedBytes
func SparkDownloadedBytes(n C.uintptr_t) C.int64_t {
	return C.int64_t(downloadTask(n).Received())
}

//export SparkCancelDownload
func SparkCancelDownload(n C.uintptr_t) { downloadTask(n).Cancel() }

//export SparkFreeDownload
func SparkFreeDownload(n C.uintptr_t) {
	downloadTask(n).Cancel()
	cgo.Handle(n).Delete()
}
