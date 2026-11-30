# 03-models/02-default-model：模型默认值配置与保存
# 覆盖：预置厂商选择、API Key/Base URL 输入、温度滑杆、Max Tokens、保存
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "03-models" "02-default-model" "模型默认值保存"

nav "models"
switch_project exe2e001 || expect_step "switch-project" 0
sleep 3
snap >/dev/null

expect_text "默认模型 · 开发者免费使用" "model-section"
grep -qE 'combobox .*选择预置厂商' "$E2E_SNAP_FILE" && _step "vendor-select" 1 || _step "vendor-select" 0
grep -qE 'textbox "API Key"' "$E2E_SNAP_FILE" && _step "api-key-input" 1 || _step "api-key-input" 0
grep -qE 'textbox "Base URL"' "$E2E_SNAP_FILE" && _step "base-url-input" 1 || _step "base-url-input" 0
grep -qE 'combobox "如 gpt-4o-mini"' "$E2E_SNAP_FILE" && _step "model-select" 1 || _step "model-select" 0
grep -qE 'slider' "$E2E_SNAP_FILE" && _step "temperature-slider" 1 || _step "temperature-slider" 0
grep -qE 'spinbutton "Max Tokens"' "$E2E_SNAP_FILE" && _step "max-tokens" 1 || _step "max-tokens" 0
grep -qE 'button "保存"' "$E2E_SNAP_FILE" && _step "save-button" 1 || _step "save-button" 0
shot "model-form"

# 预置厂商选项
VREF=$(grep -E 'combobox .*选择预置厂商' "$E2E_SNAP_FILE" | grep -o 'ref=e[0-9]*' | head -1 | cut -c5-)
if [ -n "$VREF" ]; then
  cli click "@$VREF" >/dev/null 2>&1
  sleep 1.3
  snap >/dev/null
  if grep -qE '^[[:space:]]*-[[:space:]]+option "' "$E2E_SNAP_FILE"; then
    _step "vendor-options" 1
    NV=$(grep -E '^[[:space:]]*-[[:space:]]+option "' "$E2E_SNAP_FILE" | wc -l | tr -d ' ')
    _step "vendor-count" 1 "共 $NV 个厂商"
    press_key Escape
  else
    _step "vendor-options" 0 "无选项"
    _step "vendor-count" 0 "skip"
  fi
  sleep 0.8
fi

# 修改 Max Tokens 并保存（保存到本地项目配置）
snap >/dev/null
MT=$(grep -E 'spinbutton "Max Tokens"' "$E2E_SNAP_FILE" | grep -o 'ref=e[0-9]*' | head -1 | cut -c5-)
if [ -n "$MT" ]; then
  cli fill "@$MT" -- "2048" >/dev/null 2>&1
  sleep 0.5
  find_role_click button "保存" >/dev/null 2>&1
  SAVED=0
  for i in 1 2 3 4; do
    sleep 1.5
    snap >/dev/null
    if grep -qiE '保存成功|已保存|saved' "$E2E_SNAP_FILE"; then SAVED=1; break; fi
    grep -F 'spinbutton "Max Tokens"' "$E2E_SNAP_FILE" | grep -q '2048' && { SAVED=1; break; }
  done
  expect_step "saved" "$SAVED" "Max Tokens 未保存"
  # 复原
  cli fill "@$MT" -- "1024" >/dev/null 2>&1
  sleep 0.4
  find_role_click button "保存" >/dev/null 2>&1
  sleep 1.5
else
  _step "saved" 0 "无 Max Tokens 输入"
fi
shot "saved"

collect_page_errors
case_end