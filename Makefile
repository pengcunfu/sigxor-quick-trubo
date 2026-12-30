# ============================================================
#  SigxorVpn - build / release entry point
#  Run `make` (or `make help`) for the target list.
#
#  KEEP THIS FILE PURE ASCII. GNU Make on Windows transcodes
#  non-ASCII text read from the makefile, so UTF-8 comments and
#  strings come out as mojibake in `make help`.
#  Check: LC_ALL=C grep -c '[^ -~	]' Makefile    # must be 0
# ============================================================

# --- Windows shell bootstrap (do not remove) -----------------------------
ifeq ($(OS),Windows_NT)
  sp       := $(subst ,, )
  GIT_ROOT := $(patsubst %/cmd,%,$(firstword $(filter %/cmd,$(subst ;, ,$(subst \,/,$(PATH))))))
  ifeq ($(wildcard $(GIT_ROOT)/usr/bin/sh.exe),)
    GIT_ROOT := $(firstword $(foreach d,C:/Program$(sp)Files/Git C:/Program$(sp)Files$(sp)(x86)/Git,\
                  $(if $(wildcard $(d)/usr/bin/sh.exe),$(d))))
  endif
  ifneq ($(GIT_ROOT),)
    PATH_SEP := $(if $(findstring ;,$(PATH)),;,:)
    SHELL    := $(GIT_ROOT)/usr/bin/sh.exe
    export PATH := $(GIT_ROOT)/usr/bin$(PATH_SEP)$(PATH)
  endif
endif

# ============================================================
#  CONFIG
# ============================================================
APP_ID := SigxorVpn
WAILS  ?= wails

VER := $(strip $(file <VERSION))

PS ?= $(if $(wildcard C:/Program$(sp)Files/PowerShell/7/pwsh.exe),pwsh,powershell)

ARGS      ?=

# ============================================================
.DEFAULT_GOAL := help

.PHONY: help build run test publish package verify release clean

help:
	@echo "$(APP_ID) - available commands"
	@echo "$(if $(VER),  current version: $(VER),[warn] VERSION file missing)"
	@echo ""
	@echo "  make build         Build Wails desktop app -> build/bin/$(APP_ID).exe"
	@echo "  make run           Run in Wails dev mode"
	@echo "  make test          Run Go unit tests"
	@echo "  make publish       Portable zip -> publish/release/$(APP_ID)-<ver>-win-x64.zip"
	@echo "  make package       NSIS installer -> publish/release/$(APP_ID)-<ver>-win-x64-setup.exe"
	@echo "  make verify        Check VERSION / wails.json / CHANGELOG agree"
	@echo "  make release       verify, then tag v<VER> and push"
	@echo "  make clean         Remove build output"

build:
	@$(WAILS) build -clean

run:
	@$(WAILS) dev

test:
	@go test ./...

publish: build
	@$(PS) -NoProfile -ExecutionPolicy Bypass -File scripts/publish.ps1 $(ARGS)

package:
	@$(WAILS) build -nsis -clean
	@$(PS) -NoProfile -ExecutionPolicy Bypass -File scripts/package.ps1 $(ARGS)

verify:
	@$(PS) -NoProfile -ExecutionPolicy Bypass -File scripts/verify-version.ps1 $(ARGS)

release: verify
	@git diff --quiet && git diff --cached --quiet || { echo "[error] working tree is dirty - commit the version bump first"; exit 1; }
	@git rev-parse -q --verify "refs/tags/v$(VER)" >/dev/null && { echo "[error] tag v$(VER) already exists"; exit 1; } || true
	@git tag -a "v$(VER)" -m "$(APP_ID) v$(VER)"
	@echo "[ok] tagged v$(VER)"
	@git push origin "v$(VER)"
	@echo "[ok] pushed v$(VER)"

clean:
	@rm -rf build/bin frontend/wailsjs publish/release
	@echo "[ok] cleaned build output"
