package usecase

import (
	"encoding/json"

	"github.com/javidrasouli/cloud-capacity-api/internal/delivery/http/dto"
	"github.com/javidrasouli/cloud-capacity-api/internal/model"
)

func allocationBodyBytes(a model.Allocation, productCode string) ([]byte, error) {
	return json.Marshal(dto.Allocation(a, productCode))
}
