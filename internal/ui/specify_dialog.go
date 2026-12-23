package ui

import (
	"strings"

	"github.com/lxn/walk"
	. "github.com/lxn/walk/declarative"
)

func showSpecifyDialog(owner walk.Form, initialDirectory string, submitCallback func(string, []string)) {
	var dialogWindow *walk.Dialog
	var rootDirectoryEdit *walk.LineEdit
	var folderNamesEdit *walk.TextEdit

	accept := func() {
		rootDirectory := strings.TrimSpace(rootDirectoryEdit.Text())
		folderNames := strings.Split(folderNamesEdit.Text(), "\n")
		if rootDirectory == "" || len(folderNames) == 0 || strings.TrimSpace(folderNamesEdit.Text()) == "" {
			walk.MsgBox(dialogWindow, "输入不完整", "请选择根目录并输入至少一个文件夹名称。", walk.MsgBoxIconWarning)
			return
		}
		submitCallback(rootDirectory, folderNames)
		dialogWindow.Accept()
	}

	browse := func() {
		fileDialog := new(walk.FileDialog)
		fileDialog.Title = "选择 Telegram 根目录"
		fileDialog.FilePath = rootDirectoryEdit.Text()
		accepted, browseError := fileDialog.ShowBrowseFolder(dialogWindow)
		if browseError != nil {
			walk.MsgBox(dialogWindow, "选择目录失败", browseError.Error(), walk.MsgBoxIconError)
			return
		}
		if accepted {
			rootDirectoryEdit.SetText(fileDialog.FilePath)
		}
	}

	dialogDefinition := Dialog{
		AssignTo: &dialogWindow,
		Title:    "指定 Telegram 文件夹",
		MinSize:  Size{Width: 520, Height: 420},
		Layout:   VBox{},
		Children: []Widget{
			GroupBox{
				Title:  "根目录",
				Layout: HBox{},
				Children: []Widget{
					LineEdit{AssignTo: &rootDirectoryEdit, Text: initialDirectory},
					PushButton{Text: "浏览", OnClicked: browse},
				},
			},
			Label{Text: "每行输入一个文件夹名称。必须全部找到才会更新主列表："},
			TextEdit{AssignTo: &folderNamesEdit, VScroll: true},
			Composite{
				Layout: HBox{},
				Children: []Widget{
					HSpacer{},
					PushButton{Text: "取消", OnClicked: func() { dialogWindow.Cancel() }},
					PushButton{Text: "开始扫描", OnClicked: accept},
				},
			},
		},
	}

	if createError := dialogDefinition.Create(owner); createError != nil {
		walk.MsgBox(owner, "创建对话框失败", createError.Error(), walk.MsgBoxIconError)
		return
	}
	dialogWindow.Run()
}
