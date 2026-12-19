#!/usr/bin/env bash
set -euo pipefail

root=$(cd "$(dirname "$0")/.." && pwd)
backup_dir="$root/backups"

usage() {
  cat <<'EOF'
用法：scripts/backup.sh <backup|list|restore> [备份文件]
  backup           使用 docker compose mysqldump 导出压缩备份至 backups/ 并输出 SHA256
  list             列出 backups/ 下已有备份文件及大小
  restore <file>   从指定 .sql.gz 备份恢复至当前 MySQL 数据库（需手动确认）
  -h, --help       显示帮助信息
EOF
}

load_env() {
  if [ ! -f "$root/.env" ]; then
    echo "错误：未找到 $root/.env" >&2
    exit 1
  fi
  set -a
  # shellcheck disable=SC1091
  . "$root/.env"
  set +a
  db_pass="${MYSQL_ROOT_PASSWORD:-${SW_DB_PASSWORD:-}}"
  db_name="${MYSQL_DATABASE:-${SW_DB_NAME:-sw_platform}}"
  if [ -z "$db_pass" ]; then
    echo "错误：.env 中 MYSQL_ROOT_PASSWORD / SW_DB_PASSWORD 为空" >&2
    exit 1
  fi
}

sha256_of() {
  local f=$1
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$f" | awk '{print $1}'
  elif command -v shasum >/dev/null 2>&1; then
    shasum -a 256 "$f" | awk '{print $1}'
  else
    echo "unavailable"
  fi
}

cmd=${1:-backup}
case "$cmd" in
  -h|--help)
    usage
    exit 0
    ;;
  backup)
    load_env
    mkdir -p "$backup_dir"
    ts=$(date +%Y%m%d-%H%M%S)
    out="$backup_dir/${db_name}_${ts}.sql.gz"
    (
      cd "$root"
      docker compose exec -T -e MYSQL_PWD="$db_pass" mysql \
        mysqldump -uroot --single-transaction --routines --triggers "$db_name"
    ) | gzip -c > "$out"
    if [ ! -s "$out" ]; then
      rm -f "$out"
      echo "错误：备份文件为空，已删除" >&2
      exit 1
    fi
    sz=$(du -h "$out" | awk '{print $1}')
    sum=$(sha256_of "$out")
    echo "备份成功：$out"
    echo "数据库：$db_name | 体积：$sz | SHA256：$sum"
    ;;
  list)
    if [ ! -d "$backup_dir" ]; then
      echo "暂无备份目录：$backup_dir"
      exit 0
    fi
    ls -lh "$backup_dir"/*.sql.gz 2>/dev/null || echo "backups/ 下暂无 .sql.gz 备份文件"
    ;;
  restore)
    file=${2:-}
    if [ -z "$file" ] || [ ! -f "$file" ]; then
      echo "错误：请提供有效的 .sql.gz 备份文件路径" >&2
      exit 1
    fi
    load_env
    echo "正在恢复备份 $file 至数据库 $db_name ..."
    gzip -dc "$file" | (
      cd "$root"
      docker compose exec -T -e MYSQL_PWD="$db_pass" mysql mysql -uroot "$db_name"
    )
    echo "恢复完成：$db_name"
    ;;
  *)
    usage >&2
    exit 2
    ;;
esac
