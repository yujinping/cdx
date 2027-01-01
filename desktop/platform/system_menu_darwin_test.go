//go:build darwin

package platform

import (
	"testing"

	"github.com/yujinping/cdx/desktop/internal/systemmenutest"
)

func TestLocalizeSystemMenusChangesTitlesInPlace(t *testing.T) {
	got, ok := systemmenutest.LocalizedSnapshot()
	if !ok {
		t.Fatal("could not build the AppKit menu fixture")
	}

	want := `app-parent|CDX
app-item|隐藏 CDX|hide:|h|cmd=1|option=0|shift=0|control=0|enabled=1|state=0|tag=101
app-item|隐藏其他|hideOtherApplications:|h|cmd=1|option=1|shift=0|control=0|enabled=1|state=0|tag=102
app-item|全部显示|unhideAllApplications:| |cmd=0|option=0|shift=0|control=0|enabled=0|state=1|tag=103
app-item|退出 CDX|terminate:|q|cmd=1|option=0|shift=0|control=0|enabled=1|state=0|tag=104
app-nontarget|保留动作|keepAction:|x|cmd=0|option=1|shift=1|control=0|enabled=0|state=1|tag=105
window-parent|窗口
window-sub|窗口
window-item|最小化|performMiniaturize:|m|cmd=1|option=0|shift=0|control=0|enabled=1|state=0|tag=201
window-item|缩放|performZoom:| |cmd=0|option=0|shift=0|control=0|enabled=1|state=0|tag=202
window-item|切换全屏幕|toggleFullScreen:|f|cmd=1|option=0|shift=0|control=1|enabled=1|state=0|tag=203
window-item|前置全部窗口|arrangeInFront:| |cmd=0|option=0|shift=0|control=0|enabled=1|state=0|tag=206
window-nontarget|其他项目|keepWindowAction:|w|cmd=0|option=0|shift=1|control=1|enabled=1|state=0|tag=204
window-dynamic|项目 A|makeKeyAndOrderFront:| |cmd=0|option=0|shift=0|control=0|enabled=1|state=0|tag=205
file-parent|文件
file-item|保留动作|terminate:|t|cmd=1|option=0|shift=0|control=0|enabled=1|state=0|tag=301
`
	if got != want {
		t.Fatalf("localized AppKit menu snapshot:\n%s\nwant:\n%s", got, want)
	}
}
