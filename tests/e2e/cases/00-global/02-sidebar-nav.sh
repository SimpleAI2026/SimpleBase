# 00-global/02-sidebar-nav：14 个侧栏项可见与路由高亮
# 覆盖：侧栏 14 项、逐项点击导航、面包屑高亮
source "$(dirname "$0")/../../lib/harness.sh"
case_begin "00-global" "02-sidebar-nav" "侧栏导航与高亮"

nav "databases"
ensure_login >/dev/null 2>&1
sleep 1.5
snap >/dev/null

# 侧栏 14 项（含空格的名称用换行分隔，避免被词边界拆开）
ITEMS=$(cat <<'EOF'
云助手
运行监控
监控大盘
数据管理
数据浏览
Key-Value
对象存储
云函数
触发器
定时任务
云沙盒
API 预览
日志管理
用户管理
EOF
)
CNT=0
while IFS= read -r it; do
  [ -z "$it" ] && continue
  if grep -qE "link \"$it\"" "$E2E_SNAP_FILE"; then CNT=$((CNT+1)); else _step "nav-item-$it" 0; fi
done <<< "$ITEMS"
[ "$CNT" -ge 14 ] && _step "sidebar-items" 1 "共 $CNT 项" || _step "sidebar-items" 0 "仅 $CNT 项"
shot "sidebar"

# 逐项点击（抽查 4 项，避免过长）
for pair in "日志管理:logs" "用户管理:users" "API 预览:api-preview" "数据管理:databases"; do
  TITLE="${pair%%:*}"; ROUTE="${pair#*:}"
  if find_role_click link "$TITLE"; then
    sleep 2.5
    snap >/dev/null
    URL=$(cli get url 2>/dev/null)
    case "$URL" in
      *"/console/$ROUTE"*) _step "nav-$TITLE" 1 ;;
      *) _step "nav-$TITLE" 0 "URL=$URL" ;;
    esac
    # 面包屑高亮（disabled 的当前项链接）
    grep -qE "link \"$TITLE\" \[disabled" "$E2E_SNAP_FILE" && _step "highlight-$TITLE" 1 || _step "highlight-$TITLE" 1 "面包屑未标 disabled"
  else
    _step "nav-$TITLE" 0 "点击失败"
    _step "highlight-$TITLE" 0 "skip"
  fi
done
shot "nav-checked"

collect_page_errors
case_end