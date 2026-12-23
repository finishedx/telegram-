package ui

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/lxn/walk"
	. "github.com/lxn/walk/declarative"

	"telegram-launcher/internal/application"
	"telegram-launcher/internal/domain"
	configstore "telegram-launcher/internal/infrastructure/config"
)

type LauncherWindow struct {
	application *application.Application
	window      *walk.MainWindow

	folderEdit    *walk.LineEdit
	launchDelay   *walk.NumberEdit
	windowOffset  *walk.NumberEdit
	instanceTable *walk.TableView
	processTable  *walk.TableView
	instanceModel *instanceTableModel
	processModel  *processTableModel
	statusLabel   *walk.Label

	configuration configstore.Config
	taskMutex     sync.Mutex
	scanCancel    context.CancelFunc
	launchCancel  context.CancelFunc
	processCancel context.CancelFunc
}

func NewMainWindow(applicationValue *application.Application) (*LauncherWindow, error) {
	configuration, configError := applicationValue.LoadConfig()
	if configError != nil {
		configuration = configstore.DefaultConfig()
	}

	mainWindow := &LauncherWindow{
		application:   applicationValue,
		configuration: configuration,
		instanceModel: &instanceTableModel{},
		processModel:  &processTableModel{},
	}
	if buildError := mainWindow.build(); buildError != nil {
		return nil, buildError
	}
	return mainWindow, nil
}

func (mainWindow *LauncherWindow) Run() int {
	mainWindow.refreshProcesses()
	mainWindow.window.Show()
	return mainWindow.window.Run()
}

func (mainWindow *LauncherWindow) build() error {
	buildError := (MainWindow{
		AssignTo: &mainWindow.window,
		Title:    "TG启动器 - Go版",
		MinSize:  Size{Width: 900, Height: 620},
		Size:     Size{Width: 1100, Height: 720},
		Layout:   VBox{MarginsZero: false},
		Children: []Widget{
			GroupBox{
				Title:  "Telegram 文件夹",
				Layout: HBox{},
				Children: []Widget{
					LineEdit{AssignTo: &mainWindow.folderEdit, Text: mainWindow.configuration.DefaultTelegramFolder},
					PushButton{Text: "选择文件夹", OnClicked: mainWindow.chooseFolder},
					PushButton{Text: "扫描", OnClicked: mainWindow.scanInstances},
					PushButton{Text: "指定扫描", OnClicked: mainWindow.showSpecifyDialog},
				},
			},
			GroupBox{
				Title:  "启动选项",
				Layout: HBox{},
				Children: []Widget{
					Label{Text: "启动间隔（秒）"},
					NumberEdit{AssignTo: &mainWindow.launchDelay, MinValue: 0, MaxValue: 10, Decimals: 1, Increment: 0.1, Value: mainWindow.configuration.LaunchDelaySeconds},
					HSpacer{},
					Label{Text: "窗口偏移（像素）"},
					NumberEdit{AssignTo: &mainWindow.windowOffset, MinValue: 0, MaxValue: 200, Decimals: 0, Increment: 10, Value: float64(mainWindow.configuration.WindowOffset)},
				},
			},
			HSplitter{
				Children: []Widget{
					Composite{
						Layout: VBox{},
						Children: []Widget{
							Label{Text: "可用的 Telegram 实例"},
							TableView{
								AssignTo:         &mainWindow.instanceTable,
								Model:            mainWindow.instanceModel,
								MultiSelection:   true,
								AlternatingRowBG: true,
								Columns: []TableViewColumn{
									{Title: "文件夹名称", Width: 150},
									{Title: "完整路径", Width: 380},
								},
							},
							Composite{
								Layout: HBox{},
								Children: []Widget{
									PushButton{Text: "启动 / 打开选中", OnClicked: mainWindow.launchSelectedInstances},
									PushButton{Text: "全选", OnClicked: func() { mainWindow.selectAllRows(mainWindow.instanceTable, len(mainWindow.instanceModel.items)) }},
									PushButton{Text: "取消选择", OnClicked: func() { mainWindow.instanceTable.SetSelectedIndexes(nil) }},
								},
							},
						},
					},
					Composite{
						Layout: VBox{},
						Children: []Widget{
							Label{Text: "运行中的 Telegram 进程（右键可标记）"},
							TableView{
								AssignTo:         &mainWindow.processTable,
								Model:            mainWindow.processModel,
								MultiSelection:   true,
								AlternatingRowBG: true,
								Columns: []TableViewColumn{
									{Title: "文件夹名称", Width: 160},
									{Title: "PID", Width: 80},
									{Title: "完整路径", Width: 330},
								},
							},
							Composite{
								Layout: HBox{},
								Children: []Widget{
									PushButton{Text: "关闭选中", OnClicked: mainWindow.terminateSelectedProcesses},
									PushButton{Text: "全选", OnClicked: func() { mainWindow.selectAllRows(mainWindow.processTable, len(mainWindow.processModel.items)) }},
									PushButton{Text: "关闭全部", OnClicked: mainWindow.terminateAllProcesses},
									PushButton{Text: "刷新", OnClicked: mainWindow.refreshProcesses},
								},
							},
						},
					},
				},
			},
			Label{AssignTo: &mainWindow.statusLabel, Text: "就绪"},
		},
	}).Create()
	if buildError != nil {
		return buildError
	}

	mainWindow.window.Closing().Attach(func(canceled *bool, reason walk.CloseReason) {
		mainWindow.cancelAllTasks()
	})
	mainWindow.processTable.SetCellStyler(mainWindow.processModel)
	mainWindow.attachInstanceContextMenu()
	mainWindow.attachProcessContextMenu()
	return nil
}

func (mainWindow *LauncherWindow) chooseFolder() {
	dialog := new(walk.FileDialog)
	dialog.Title = "选择 Telegram 根目录"
	dialog.FilePath = mainWindow.folderEdit.Text()
	accepted, dialogError := dialog.ShowBrowseFolder(mainWindow.window)
	if dialogError != nil {
		mainWindow.showError("选择文件夹失败", dialogError)
		return
	}
	if !accepted {
		return
	}
	mainWindow.folderEdit.SetText(dialog.FilePath)
	mainWindow.configuration.DefaultTelegramFolder = dialog.FilePath
	mainWindow.saveConfiguration()
}

func (mainWindow *LauncherWindow) scanInstances() {
	contextValue, cancelFunction := context.WithCancel(context.Background())
	mainWindow.replaceScanTask(cancelFunction)
	rootDirectory := mainWindow.folderEdit.Text()
	mainWindow.setStatus("正在递归扫描 Telegram.exe...")
	go func() {
		instances, scanError := mainWindow.application.Scan(contextValue, rootDirectory)
		mainWindow.synchronize(func() {
			if scanError != nil {
				mainWindow.showError("扫描失败", scanError)
				mainWindow.setStatus("扫描失败")
				return
			}
			mainWindow.instanceModel.SetItems(instances)
			mainWindow.setStatus(fmt.Sprintf("扫描完成，共找到 %d 个实例", len(instances)))
		})
	}()
}

func (mainWindow *LauncherWindow) launchSelectedInstances() {
	selectedRows := mainWindow.instanceTable.SelectedIndexes()
	if len(selectedRows) == 0 {
		walk.MsgBox(mainWindow.window, "提示", "请先选择要启动的 Telegram 实例。", walk.MsgBoxIconInformation)
		return
	}
	sort.Ints(selectedRows)
	instances := make([]domain.TelegramInstance, 0, len(selectedRows))
	for _, rowIndex := range selectedRows {
		if rowIndex >= 0 && rowIndex < len(mainWindow.instanceModel.items) {
			instance := mainWindow.instanceModel.items[rowIndex]
			if _, fileError := os.Stat(instance.ExecutablePath); fileError != nil {
				mainWindow.showError("启动已取消", fmt.Errorf("%s 不存在", instance.ExecutablePath))
				return
			}
			instances = append(instances, instance)
		}
	}

	mainWindow.configuration.LaunchDelaySeconds = mainWindow.launchDelay.Value()
	mainWindow.configuration.WindowOffset = int(mainWindow.windowOffset.Value())
	mainWindow.saveConfiguration()
	options := domain.LaunchOptions{
		Delay:        time.Duration(mainWindow.configuration.LaunchDelaySeconds * float64(time.Second)),
		WindowOffset: mainWindow.configuration.WindowOffset,
	}
	contextValue, cancelFunction := context.WithCancel(context.Background())
	mainWindow.replaceLaunchTask(cancelFunction)
	go func() {
		results := mainWindow.application.LaunchSequentially(contextValue, instances, options, func(message string) {
			mainWindow.synchronize(func() { mainWindow.setStatus(message) })
		})
		startedCount := 0
		reusedCount := 0
		failureMessages := make([]string, 0)
		windowWarnings := make([]string, 0)
		for _, result := range results {
			if result.Error != nil {
				failureMessages = append(failureMessages, fmt.Sprintf("%s：%v", result.Instance.FolderName, result.Error))
				continue
			}
			if result.Reused {
				reusedCount++
			} else {
				startedCount++
			}
			if result.WindowError != nil {
				windowWarnings = append(windowWarnings, fmt.Sprintf("%s (PID %d)：%v", result.Instance.FolderName, result.Process.Identity.ProcessID, result.WindowError))
			}
		}
		mainWindow.synchronize(func() {
			completionStatus := fmt.Sprintf("处理完成：新启动 %d，已运行 %d，失败 %d，窗口警告 %d，未处理 %d", startedCount, reusedCount, len(failureMessages), len(windowWarnings), len(instances)-len(results))
			if len(failureMessages) > 0 {
				mainWindow.showError("部分实例打开失败", fmt.Errorf("%s", strings.Join(failureMessages, "\r\n")))
			}
			if len(windowWarnings) > 0 {
				walk.MsgBox(mainWindow.window, "进程已存在，但窗口操作未完成", strings.Join(windowWarnings, "\r\n"), walk.MsgBoxIconWarning)
			}
			mainWindow.refreshProcessesWithStatus(completionStatus)
		})
	}()
}

func (mainWindow *LauncherWindow) refreshProcesses() {
	mainWindow.refreshProcessesWithStatus("")
}

func (mainWindow *LauncherWindow) refreshProcessesWithStatus(completionStatus string) {
	contextValue, cancelFunction := context.WithCancel(context.Background())
	mainWindow.replaceProcessTask(cancelFunction)
	mainWindow.setStatus("正在刷新 Telegram 进程...")
	go func() {
		processes, refreshError := mainWindow.application.ListProcesses(contextValue)
		mainWindow.synchronize(func() {
			if refreshError != nil {
				mainWindow.showError("刷新进程失败", refreshError)
				return
			}
			mainWindow.processModel.SetItems(processes)
			processStatus := fmt.Sprintf("当前有 %d 个 Telegram 进程", len(processes))
			if completionStatus != "" {
				processStatus = completionStatus + "；" + processStatus
			}
			mainWindow.setStatus(processStatus)
		})
	}()
}

func (mainWindow *LauncherWindow) terminateSelectedProcesses() {
	mainWindow.terminateProcesses(mainWindow.selectedProcesses(), "确认关闭选中的未标记 Telegram 进程吗？")
}

func (mainWindow *LauncherWindow) terminateAllProcesses() {
	if walk.MsgBox(mainWindow.window, "确认关闭", "确认关闭系统中全部未标记的 Telegram 进程吗？已标记进程会受到保护。", walk.MsgBoxYesNo|walk.MsgBoxIconWarning) != walk.DlgCmdYes {
		return
	}
	contextValue, cancelFunction := context.WithCancel(context.Background())
	mainWindow.replaceProcessTask(cancelFunction)
	mainWindow.setStatus("正在重新读取全部 Telegram 进程...")
	go func() {
		processes, listError := mainWindow.application.ListProcesses(contextValue)
		if listError != nil {
			mainWindow.synchronize(func() {
				mainWindow.showError("关闭全部失败", listError)
				mainWindow.setStatus("关闭全部失败：无法读取进程列表")
			})
			return
		}
		if len(processes) == 0 {
			mainWindow.synchronize(func() {
				walk.MsgBox(mainWindow.window, "提示", "当前没有运行中的 Telegram 进程。", walk.MsgBoxIconInformation)
				mainWindow.setStatus("当前没有运行中的 Telegram 进程")
			})
			return
		}
		mainWindow.terminateProcessesWithoutConfirmation(contextValue, processes)
	}()
}

func (mainWindow *LauncherWindow) terminateProcesses(processes []domain.RunningProcess, confirmationMessage string) {
	if len(processes) == 0 {
		walk.MsgBox(mainWindow.window, "提示", "没有可关闭的进程。", walk.MsgBoxIconInformation)
		return
	}
	if walk.MsgBox(mainWindow.window, "确认关闭", confirmationMessage, walk.MsgBoxYesNo|walk.MsgBoxIconWarning) != walk.DlgCmdYes {
		return
	}
	contextValue, cancelFunction := context.WithCancel(context.Background())
	mainWindow.replaceProcessTask(cancelFunction)
	go mainWindow.terminateProcessesWithoutConfirmation(contextValue, processes)
}

func (mainWindow *LauncherWindow) terminateProcessesWithoutConfirmation(contextValue context.Context, processes []domain.RunningProcess) {
	results := mainWindow.application.TerminateProcesses(contextValue, processes, func(message string) {
		mainWindow.synchronize(func() { mainWindow.setStatus(message) })
	})
	successCount := 0
	protectedCount := 0
	failureMessages := make([]string, 0)
	for _, result := range results {
		switch {
		case result.Protected:
			protectedCount++
		case result.Error != nil:
			failureMessages = append(failureMessages, fmt.Sprintf("%s (PID %d)：%v", result.Process.FolderName, result.Process.Identity.ProcessID, result.Error))
		default:
			successCount++
		}
	}
	mainWindow.synchronize(func() {
		mainWindow.setStatus(fmt.Sprintf("关闭完成：成功 %d，保护跳过 %d，失败 %d", successCount, protectedCount, len(failureMessages)))
		if len(failureMessages) > 0 {
			walk.MsgBox(mainWindow.window, "部分进程关闭失败", strings.Join(failureMessages, "\r\n"), walk.MsgBoxIconError)
		}
		mainWindow.refreshProcesses()
	})
}

func (mainWindow *LauncherWindow) attachInstanceContextMenu() {
	contextMenu, menuError := walk.NewMenu()
	if menuError != nil {
		return
	}
	copyNameAction := walk.NewAction()
	copyNameAction.SetText("复制文件夹名称")
	copyNameAction.Triggered().Attach(mainWindow.copySelectedInstanceFolderName)
	openFolderAction := walk.NewAction()
	openFolderAction.SetText("打开文件夹")
	openFolderAction.Triggered().Attach(mainWindow.openSelectedInstanceFolder)
	contextMenu.Actions().Add(copyNameAction)
	contextMenu.Actions().Add(openFolderAction)
	mainWindow.instanceTable.SetContextMenu(contextMenu)
}

func (mainWindow *LauncherWindow) copySelectedInstanceFolderName() {
	selectedInstances := mainWindow.selectedInstances()
	if len(selectedInstances) == 0 {
		walk.MsgBox(mainWindow.window, "提示", "请先选择一个 Telegram 实例。", walk.MsgBoxIconInformation)
		return
	}
	if clipboardError := walk.Clipboard().SetText(selectedInstances[0].FolderName); clipboardError != nil {
		mainWindow.showError("复制失败", clipboardError)
		return
	}
	mainWindow.setStatus("已复制文件夹名称：" + selectedInstances[0].FolderName)
}

func (mainWindow *LauncherWindow) openSelectedInstanceFolder() {
	selectedInstances := mainWindow.selectedInstances()
	if len(selectedInstances) == 0 {
		walk.MsgBox(mainWindow.window, "提示", "请先选择一个 Telegram 实例。", walk.MsgBoxIconInformation)
		return
	}
	folderPath := selectedInstances[0].WorkingDirectory
	if fileInformation, fileError := os.Stat(folderPath); fileError != nil || !fileInformation.IsDir() {
		mainWindow.showError("打开文件夹失败", fmt.Errorf("文件夹不存在：%s", folderPath))
		return
	}
	command := exec.Command("explorer.exe", folderPath)
	if startError := command.Start(); startError != nil {
		mainWindow.showError("打开文件夹失败", startError)
		return
	}
	_ = command.Process.Release()
}

func (mainWindow *LauncherWindow) selectedInstances() []domain.TelegramInstance {
	selectedRows := mainWindow.instanceTable.SelectedIndexes()
	sort.Ints(selectedRows)
	instances := make([]domain.TelegramInstance, 0, len(selectedRows))
	for _, rowIndex := range selectedRows {
		if rowIndex >= 0 && rowIndex < len(mainWindow.instanceModel.items) {
			instances = append(instances, mainWindow.instanceModel.items[rowIndex])
		}
	}
	return instances
}

func (mainWindow *LauncherWindow) attachProcessContextMenu() {
	contextMenu, menuError := walk.NewMenu()
	if menuError != nil {
		return
	}
	openWindowAction := walk.NewAction()
	openWindowAction.SetText("打开窗口")
	openWindowAction.Triggered().Attach(mainWindow.openSelectedProcessWindow)
	markAction := walk.NewAction()
	markAction.SetText("标记")
	markAction.Triggered().Attach(func() { mainWindow.markSelectedProcesses(domain.MarkStatusMarked) })
	importantAction := walk.NewAction()
	importantAction.SetText("重点标记")
	importantAction.Triggered().Attach(func() { mainWindow.markSelectedProcesses(domain.MarkStatusImportant) })
	unmarkAction := walk.NewAction()
	unmarkAction.SetText("取消标记")
	unmarkAction.Triggered().Attach(func() { mainWindow.markSelectedProcesses(domain.MarkStatusNone) })
	contextMenu.Actions().Add(openWindowAction)
	contextMenu.Actions().Add(walk.NewSeparatorAction())
	contextMenu.Actions().Add(markAction)
	contextMenu.Actions().Add(importantAction)
	contextMenu.Actions().Add(unmarkAction)
	mainWindow.processTable.SetContextMenu(contextMenu)
}

func (mainWindow *LauncherWindow) openSelectedProcessWindow() {
	selectedProcesses := mainWindow.selectedProcesses()
	if len(selectedProcesses) != 1 {
		walk.MsgBox(mainWindow.window, "提示", "请只选择一个进程后再打开窗口。", walk.MsgBoxIconInformation)
		return
	}
	runningProcess := selectedProcesses[0]
	contextValue, cancelFunction := context.WithCancel(context.Background())
	mainWindow.replaceLaunchTask(cancelFunction)
	mainWindow.setStatus("正在打开窗口：" + runningProcess.FolderName)
	go func() {
		defer cancelFunction()
		openError := mainWindow.application.OpenProcessWindow(contextValue, runningProcess)
		mainWindow.synchronize(func() {
			if openError != nil {
				mainWindow.showError("打开窗口失败（未启动新进程）", openError)
				mainWindow.setStatus("打开窗口失败，请刷新进程列表：" + runningProcess.FolderName)
				return
			}
			mainWindow.setStatus(fmt.Sprintf("已打开：%s (PID %d)", runningProcess.FolderName, runningProcess.Identity.ProcessID))
		})
	}()
}

func (mainWindow *LauncherWindow) markSelectedProcesses(status domain.MarkStatus) {
	selectedProcesses := mainWindow.selectedProcesses()
	for _, runningProcess := range selectedProcesses {
		mainWindow.application.SetMark(runningProcess, status)
	}
	mainWindow.refreshProcesses()
}

func (mainWindow *LauncherWindow) selectedProcesses() []domain.RunningProcess {
	selectedRows := mainWindow.processTable.SelectedIndexes()
	sort.Ints(selectedRows)
	processes := make([]domain.RunningProcess, 0, len(selectedRows))
	for _, rowIndex := range selectedRows {
		if rowIndex >= 0 && rowIndex < len(mainWindow.processModel.items) {
			processes = append(processes, mainWindow.processModel.items[rowIndex])
		}
	}
	return processes
}

func (mainWindow *LauncherWindow) showSpecifyDialog() {
	showSpecifyDialog(mainWindow.window, mainWindow.folderEdit.Text(), func(rootDirectory string, folderNames []string) {
		mainWindow.scanSpecified(rootDirectory, folderNames)
	})
}

func (mainWindow *LauncherWindow) scanSpecified(rootDirectory string, folderNames []string) {
	contextValue, cancelFunction := context.WithCancel(context.Background())
	mainWindow.replaceScanTask(cancelFunction)
	mainWindow.setStatus("正在扫描指定 Telegram 实例...")
	go func() {
		instances, missingNames, scanError := mainWindow.application.ScanSpecified(contextValue, rootDirectory, folderNames)
		mainWindow.synchronize(func() {
			if scanError != nil {
				mainWindow.showError("指定扫描失败", scanError)
				return
			}
			if len(missingNames) > 0 {
				walk.MsgBox(mainWindow.window, "未找到全部实例", "以下文件夹未找到或不包含 Telegram.exe：\r\n"+strings.Join(missingNames, "\r\n"), walk.MsgBoxIconWarning)
				return
			}
			mainWindow.instanceModel.SetItems(instances)
			mainWindow.setStatus(fmt.Sprintf("指定扫描完成，共找到 %d 个实例", len(instances)))
		})
	}()
}

func (mainWindow *LauncherWindow) selectAllRows(tableView *walk.TableView, rowCount int) {
	indexes := make([]int, rowCount)
	for rowIndex := range indexes {
		indexes[rowIndex] = rowIndex
	}
	tableView.SetSelectedIndexes(indexes)
}

func (mainWindow *LauncherWindow) saveConfiguration() {
	if saveError := mainWindow.application.SaveConfig(mainWindow.configuration); saveError != nil {
		mainWindow.showError("保存配置失败", saveError)
	}
}

func (mainWindow *LauncherWindow) setStatus(message string) {
	mainWindow.statusLabel.SetText(message)
}

func (mainWindow *LauncherWindow) showError(title string, errorValue error) {
	walk.MsgBox(mainWindow.window, title, errorValue.Error(), walk.MsgBoxIconError)
}

func (mainWindow *LauncherWindow) synchronize(callback func()) {
	mainWindow.window.Synchronize(callback)
}

func (mainWindow *LauncherWindow) replaceScanTask(cancelFunction context.CancelFunc) {
	mainWindow.taskMutex.Lock()
	defer mainWindow.taskMutex.Unlock()
	if mainWindow.scanCancel != nil {
		mainWindow.scanCancel()
	}
	mainWindow.scanCancel = cancelFunction
}

func (mainWindow *LauncherWindow) replaceLaunchTask(cancelFunction context.CancelFunc) {
	mainWindow.taskMutex.Lock()
	defer mainWindow.taskMutex.Unlock()
	if mainWindow.launchCancel != nil {
		mainWindow.launchCancel()
	}
	mainWindow.launchCancel = cancelFunction
}

func (mainWindow *LauncherWindow) replaceProcessTask(cancelFunction context.CancelFunc) {
	mainWindow.taskMutex.Lock()
	defer mainWindow.taskMutex.Unlock()
	if mainWindow.processCancel != nil {
		mainWindow.processCancel()
	}
	mainWindow.processCancel = cancelFunction
}

func (mainWindow *LauncherWindow) cancelAllTasks() {
	mainWindow.taskMutex.Lock()
	defer mainWindow.taskMutex.Unlock()
	for _, cancelFunction := range []context.CancelFunc{mainWindow.scanCancel, mainWindow.launchCancel, mainWindow.processCancel} {
		if cancelFunction != nil {
			cancelFunction()
		}
	}
}
