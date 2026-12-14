# NKB Manufacturing Corporation — SOP Management & E-Signature System (Go)

A self-contained, mobile/tablet/desktop-responsive **Standard Operating Procedure (SOP) Routing, Approval, and E-Signature System** built 100% in **Golang (Go)** for **NKB Manufacturing Corporation**.

## Key Features

- **100% Golang Single Binary**: Embedded HTML templates, CSS, official NKB logo, and offline PDF.js viewer with pure-Go SQLite (`modernc.org/sqlite`, zero external DB setup or CGO required).
- **Official NKB SOP Form Layout (`.docx` Only)**:
  - Downloadable **Official NKB SOP Word Template (`.docx`)** embedded with the official NKB Manufacturing Corp. logo, repeating header (`Document No.`, `Revision No.`, `Supersedes`, `Issue Date`, `Page X of Y`, `Effective Date`), Revision History table, Sections 1–11, and `Confidential and Proprietary` footer.
  - Strict template validation — non-official Word files are automatically rejected.
- **Automatic Word-to-PDF Conversion & Inline Viewing**:
  - Uploaded `.docx` files are automatically rendered into the Official NKB SOP PDF layout with repeating headers/footers and live `Page X of Y`.
  - Inline offline **PDF.js** viewer optimized for phones, tablets, and desktops.
- **User Profile E-Signature (Draw & Upload)**:
  - Touch/stylus/mouse HTML5 **Draw E-Sign Pad** (black/blue ink, undo/clear).
  - **Upload E-Sign Image** (PNG/JPG) with automatic pure-Go white-background removal and margin trimming into crisp transparent PNGs.
  - Optional 4–8 digit **Signing PIN** protection.
- **Approver Checklist & Final Approver Workflow**:
  - Sequential **Approvers Checklist** (`#1`, `#2`, `#3`...) plus a required **Final Approver** chosen from registered users.
  - Automatic E-Signature, Full Name, Position, and Timestamp stamping onto the official NKB SOP PDF at each approval step.
  - **Return-to-Sender Revision Loop**: Disapproved SOPs return directly to the sender with remarks for Word revision and resubmission.
  - **Approved PDF Printing & Strict Copy Isolation**: Print PDF unlocks once the Final Approver signs; only the sender, selected approvers, and final approver receive copies (`403 Forbidden` for unauthorized users).
- **Admin Panel & Audit Trail**: Manage users, positions, approver eligibility, and immutable system audit logs.

## Requirements

- **Go 1.22+** (built & verified on Go 1.27)
- **Microsoft Edge** or **Google Chrome** installed locally (used headlessly for pixel-perfect PDF rendering)

## Quick Start

```powershell
# Clone the repository
git clone https://github.com/nkbearljohndelossantos-coder/SOP.git
cd SOP

# Build the single binary
go build -o nkb-sop-server.exe ./cmd/server

# Run the server (default: http://localhost:8090)
.\nkb-sop-server.exe
```

Or double-click `run.bat` on Windows.

### Configuration (Optional Environment Variables)

| Variable | Default | Description |
| :--- | :--- | :--- |
| `SOP_ADDR` | `:8090` | Listen address & port |
| `SOP_DATA_DIR` | `data` | Directory for SQLite DB & file storage |
| `SOP_BROWSER_PATH` | Auto-detected | Path to `msedge.exe` or `chrome.exe` |
| `SOP_SECURE_COOKIE` | `false` | Set `true` when serving over HTTPS |

## Running Tests

```powershell
go test -v ./...
```
