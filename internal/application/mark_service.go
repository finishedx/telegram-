package application

import (
	"sync"

	"telegram-launcher/internal/domain"
)

type MarkService struct {
	mutex sync.RWMutex
	marks map[domain.ProcessIdentity]domain.MarkStatus
}

func NewMarkService() *MarkService {
	return &MarkService{marks: make(map[domain.ProcessIdentity]domain.MarkStatus)}
}

func (service *MarkService) Set(identity domain.ProcessIdentity, status domain.MarkStatus) {
	service.mutex.Lock()
	defer service.mutex.Unlock()
	if status == domain.MarkStatusNone {
		delete(service.marks, identity)
		return
	}
	service.marks[identity] = status
}

func (service *MarkService) Get(identity domain.ProcessIdentity) domain.MarkStatus {
	service.mutex.RLock()
	defer service.mutex.RUnlock()
	status, exists := service.marks[identity]
	if !exists {
		return domain.MarkStatusNone
	}
	return status
}

func (service *MarkService) Apply(processes []domain.RunningProcess) []domain.RunningProcess {
	service.mutex.RLock()
	defer service.mutex.RUnlock()
	result := make([]domain.RunningProcess, len(processes))
	copy(result, processes)
	for processIndex := range result {
		status, exists := service.marks[result[processIndex].Identity]
		if !exists {
			status = domain.MarkStatusNone
		}
		result[processIndex].MarkStatus = status
	}
	return result
}

func (service *MarkService) IsProtected(process domain.RunningProcess) bool {
	status := service.Get(process.Identity)
	return status == domain.MarkStatusMarked || status == domain.MarkStatusImportant
}
