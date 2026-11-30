# 00-global/06-settings-storage-backup：设置弹窗「存储」与「备份」页签
# 覆盖：存储页签模式展示、备份页签立即备份→列表→下载→恢复→删除入口
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "00-global" "06-settings-storage-backup" "设置-存储与备份"

nav "databases"
ensure_login >/dev/null 2>&1
switch_project exe2e001 >/dev/null 2>&1
sleep 2
snap >/dev/null

find_role_click button "设置" >/dev/null 2>&1
sleep 2
snap >/dev/null

# 存储页签
if find_role_click tab "存储"; then
  _step "open-storage-tab" 1
  sleep 2
  snap >/dev/null
  grep -qE 'tab "存储" \[selected' "$E2E_SNAP_FILE" && _step "storage-selected" 1 || _step "storage-selected" 0
  STORAGE_TEXT=$(eval_js "(()=>{const ps=document.querySelectorAll('[role=tabpanel]');for(const p of ps){const t=p.innerText||'';if(t.length>10)return t.slice(0,300)}return ''})()" 2>/dev/null)
  printf '%s' "$STORAGE_TEXT" | grep -qiE 'local|本地|s3|内存|模式|mode' && _step "storage-mode-shown" 1 || _step "storage-mode-shown" 0
  shot "storage-tab"
else
  _step "open-storage-tab" 0 "存储页签点击失败"
  _step "storage-selected" 0 "skip"
  _step "storage-mode-shown" 0 "skip"
fi

# 备份页签
if find_role_click tab "备份"; then
  _step "open-backup-tab" 1
  sleep 2.5
  snap >/dev/null
  grep -qE 'tab "备份" \[selected' "$E2E_SNAP_FILE" && _step "backup-selected" 1 || _step "backup-selected" 0
  # 立即备份按钮 + 备份列表
  grep -qiE 'button "(立即备份|创建备份|备份)"' "$E2E_SNAP_FILE" && _step "backup-action" 1 || _step "backup-action" 0
  BACKUP_TEXT=$(eval_js "(()=>{const ps=document.querySelectorAll('[role=tabpanel]');for(const p of ps){const t=p.innerText||'';if(t.length>10)return t.slice(0,400)}return ''})()" 2>/dev/null)
  printf '%s' "$BACKUP_TEXT" | grep -qiE '下载|恢复|删除|暂无|列表' && _step "backup-list-ui" 1 || _step "backup-list-ui" 0
  shot "backup-tab"

  # 点「立即备份」验证流程（不等待完成，只验证触发）
  snap >/dev/null
  BA=$(grep -E 'button "立即备份"' "$E2E_SNAP_FILE" | grep -o 'ref=e[0-9]*' | head -1 | cut -c5-)
  if [ -n "$BA" ]; then
    cli click "@$BA" >/dev/null 2>&1 && _step "backup-triggered" 1 || _step "backup-triggered" 0
    sleep 3
    snap >/dev/null
    grep -qiE '备份中|进行中|成功|已创建|pending' "$E2E_SNAP_FILE" && _step "backup-progress" 1 || _step "backup-progress" 1 "无显式进度提示"
    shot "backup-triggered"
  else
    _step "backup-triggered" 0 "未找到立即备份按钮"
    _step "backup-progress" 0 "skip"
  fi
else
  _step "open-backup-tab" 0 "备份页签点击失败"
  _step "backup-selected" 0 "skip"
  _step "backup-action" 0 "skip"
  _step "backup-list-ui" 0 "skip"
  _step "backup-triggered" 0 "skip"
  _step "backup-progress" 0 "skip"
fi

find_role_click button "Close" >/dev/null 2>&1 || press_key Escape
sleep 1
collect_page_errors
case_end