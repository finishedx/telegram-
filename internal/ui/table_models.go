package ui

import (
	"fmt"

	"github.com/lxn/walk"

	"telegram-launcher/internal/domain"
)

type instanceTableModel struct {
	walk.TableModelBase
	items []domain.TelegramInstance
}

func (model *instanceTableModel) RowCount() int {
	return len(model.items)
}

func (model *instanceTableModel) Value(rowIndex int, columnIndex int) any {
	instance := model.items[rowIndex]
	switch columnIndex {
	case 0:
		return instance.FolderName
	case 1:
		return instance.ExecutablePath
	default:
		return nil
	}
}

func (model *instanceTableModel) SetItems(items []domain.TelegramInstance) {
	model.items = append(model.items[:0], items...)
	model.PublishRowsReset()
}

type processTableModel struct {
	walk.TableModelBase
	items []domain.RunningProcess
}

func (model *processTableModel) RowCount() int {
	return len(model.items)
}

func (model *processTableModel) Value(rowIndex int, columnIndex int) any {
	runningProcess := model.items[rowIndex]
	switch columnIndex {
	case 0:
		folderName := runningProcess.FolderName
		switch runningProcess.MarkStatus {
		case domain.MarkStatusMarked:
			return folderName + " [标记]"
		case domain.MarkStatusImportant:
			return folderName + " [重点]"
		default:
			return folderName
		}
	case 1:
		return fmt.Sprintf("%d", runningProcess.Identity.ProcessID)
	case 2:
		return runningProcess.ExecutablePath
	default:
		return nil
	}
}

func (model *processTableModel) StyleCell(style *walk.CellStyle) {
	if style.Row() < 0 || style.Row() >= len(model.items) {
		return
	}
	switch model.items[style.Row()].MarkStatus {
	case domain.MarkStatusMarked:
		style.TextColor = walk.RGB(230, 126, 34)
	case domain.MarkStatusImportant:
		style.TextColor = walk.RGB(220, 20, 60)
	}
}

func (model *processTableModel) SetItems(items []domain.RunningProcess) {
	model.items = append(model.items[:0], items...)
	model.PublishRowsReset()
}
