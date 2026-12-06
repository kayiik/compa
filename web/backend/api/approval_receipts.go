package api

import (
	"net/http"

	controlledger "github.com/kayiik/compa/pkg/compute/ledger"
	"github.com/kayiik/compa/pkg/config"
)

type approvalReceiptView struct {
	ReceiptID string `json:"receipt_id"`
	CompitaID string `json:"compita_id,omitempty"`
	Origin    string `json:"origin"`
	Tool      string `json:"tool"`
	Decision  string `json:"decision"`
	Execution string `json:"execution"`
	Reason    string `json:"reason,omitempty"`
	CreatedAt string `json:"created_at"`
}

func (h *Handler) registerApprovalReceiptRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/approvals/receipts", h.handleApprovalReceiptList)
}

func (h *Handler) handleApprovalReceiptList(w http.ResponseWriter, r *http.Request) {
	l, err := controlledger.Open(config.GetHome())
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	defer l.Close()
	receipts, err := l.ListApprovalReceipts(r.URL.Query().Get("compita_id"))
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	out := make([]approvalReceiptView, 0, len(receipts))
	for _, receipt := range receipts {
		out = append(out, approvalReceiptView{
			ReceiptID: receipt.ReceiptID, CompitaID: receipt.CompitaID,
			Origin: receipt.Origin, Tool: receipt.Tool, Decision: receipt.Decision,
			Execution: receipt.Execution, Reason: receipt.Reason,
			CreatedAt: receipt.CreatedAt.UTC().Format("2006-01-02T15:04:05.999999999Z07:00"),
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"receipts": out})
}
