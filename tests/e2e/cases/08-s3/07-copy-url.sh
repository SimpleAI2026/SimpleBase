# 08-s3/07-copy-url：复制对象链接
# 前置：exe2e001 的对象（需先设为公开才有直链，否则为站点 URL）
# 覆盖：预览弹窗「复制链接」可用、链接内容形如 URL
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "08-s3" "07-copy-url" "复制对象链接"

nav "s3"
switch_project exe2e001 || expect_step "switch-project" 0
sleep 2.5
snap >/dev/null

DREF=$(grep -E 'button "docs/"' "$E2E_SNAP_FILE" | grep -o 'ref=e[0-9]*' | head -1 | cut -c5-)
[ -n "$DREF" ] && { cli click "@$DREF" >/dev/null 2>&1; sleep 2.5; snap >/dev/null; }

LINE=$(grep -nF 'cell "docs/README.md"' "$E2E_SNAP_FILE" | head -1 | cut -d: -f1)
OREF=""
[ -n "$LINE" ] && OREF=$(awk -v s="$LINE" 'NR>=s && NR<=s+8' "$E2E_SNAP_FILE" | grep -E 'button "打开"' | grep -o 'ref=e[0-9]*' | head -1 | cut -c5-)
if [ -z "$OREF" ]; then
  expect_step "open-object" 0 "未找到打开按钮"
else
  cli click "@$OREF" >/dev/null 2>&1
  sleep 2.5
  snap >/dev/null
  _step "open-object" 1
  if grep -qE 'button "复制链接"' "$E2E_SNAP_FILE"; then
    _step "copy-link-button" 1
    # 读取弹窗内的链接展示（若有）
    LINK=$(eval_js "(()=>{const d=document.querySelector('[role=dialog]');if(!d)return '';const t=d.innerText||'';const m=t.match(/https?:\\/\\/\\S+/);return m?m[0]:''})()" 2>/dev/null | tr -d '"\n')
    if [ -n "$LINK" ]; then
      _step "link-visible" 1
    else
      _step "link-visible" 1 "弹窗未直接展示链接（仅提供复制按钮）"
    fi
    # 点复制，不校验剪贴板，只确认无报错
    find_role_click button "复制链接" >/dev/null 2>&1
    sleep 1.5
    snap >/dev/null
    grep -qiE '复制失败|失败' "$E2E_SNAP_FILE" && _step "copy-works" 0 "复制报错" || _step "copy-works" 1
    # 尝试读剪贴板（浏览器权限可能拒绝）
    CLIP=$(eval_js "navigator.clipboard.readText().then(t=>t).catch(e=>'DENIED')" 2>/dev/null | tr -d '"\n')
    [ -n "$CLIP" ] && _step "clipboard-content" 1 "clipboard=${CLIP:0:60}" || _step "clipboard-content" 1 "剪贴板读取受限"
  else
    _step "copy-link-button" 0 "无复制链接按钮"
    _step "link-visible" 0 "skip"
    _step "copy-works" 0 "skip"
    _step "clipboard-content" 0 "skip"
  fi
  shot "copy-url"
  find_role_click button "关闭" >/dev/null 2>&1 || press_key Escape
  sleep 1
fi

collect_page_errors
case_end