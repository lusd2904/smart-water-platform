//! Axum 0.8 HTTP 路由与处理器（探针、Prometheus 指标、HTTP 遥测接入、内部管理接口）。

use std::collections::BTreeMap;
use std::sync::atomic::Ordering;
use std::sync::Arc;

use axum::extract::{Path, State};
use axum::http::{header, HeaderMap, StatusCode};
use axum::response::{IntoResponse, Response};
use axum::routing::{get, post, put};
use axum::{Json, Router};
use chrono::Utc;
use rumqttc::QoS;
use serde::{Deserialize, Serialize};
use serde_json::{json, Value};
use subtle::ConstantTimeEq;
use sw_iot_core::{AuthError, AuthMode, ProtocolKind};
use sw_iot_protocols::mqtt_http::HttpIngestItem;
use sw_iot_storage::BatchSink;
use tracing::warn;
use uuid::Uuid;

use crate::state::{AppState, ALL_PROTOCOLS};

/// 构建完整 HTTP 路由表（Axum 0.8 使用 `{code}` 路径参数语法）。
pub fn build_router(state: Arc<AppState>) -> Router {
    Router::new()
        .route("/healthz", get(healthz))
        .route("/readyz", get(readyz))
        .route("/metrics", get(metrics))
        .route("/ingest/v1/http", post(ingest_http))
        .route("/internal/v1/status", get(internal_status))
        .route(
            "/internal/v1/devices/{code}/shadow",
            get(internal_get_shadow),
        )
        .route(
            "/internal/v1/devices/{code}/desired",
            put(internal_put_desired),
        )
        .route("/internal/v1/commands", post(internal_post_command))
        .with_state(state)
}

/// 常量时间校验 `X-Internal-Token` 请求头；当配置为空时直接放行。
fn verify_internal_token(headers: &HeaderMap, expected: Option<&str>) -> bool {
    let Some(exp) = expected else {
        return true;
    };
    if exp.is_empty() {
        return true;
    }
    let Some(got) = headers
        .get("X-Internal-Token")
        .and_then(|v| v.to_str().ok())
    else {
        return false;
    };
    got.as_bytes().ct_eq(exp.as_bytes()).unwrap_u8() == 1
}

fn unauthorized_response(msg: &str) -> Response {
    (
        StatusCode::UNAUTHORIZED,
        Json(json!({ "code": 401, "error": msg })),
    )
        .into_response()
}

fn ensure_internal_auth(headers: &HeaderMap, state: &AppState) -> Option<Response> {
    if verify_internal_token(headers, state.config.internal_token.as_deref()) {
        None
    } else {
        state.record_extra_auth_rejected();
        Some(unauthorized_response("内部令牌缺失或校验失败"))
    }
}

/// `GET /healthz` 存活探针。
async fn healthz() -> impl IntoResponse {
    (
        StatusCode::OK,
        Json(json!({
            "code": 0,
            "data": {
                "status": "ok",
                "service": "sw-iot-platform"
            }
        })),
    )
}

/// `GET /readyz` 就绪探针，校验热存储与可选 MySQL。
async fn readyz(State(state): State<Arc<AppState>>) -> Response {
    let mut errors = Vec::new();
    if let Err(e) = state.hot_store.ping().await {
        errors.push(format!("hot_store: {e}"));
    }
    if let Some(mysql) = &state.mysql_sink {
        if let Err(e) = mysql.ping().await {
            errors.push(format!("mysql: {e}"));
        }
    }
    if errors.is_empty() {
        (
            StatusCode::OK,
            Json(json!({
                "code": 0,
                "data": {
                    "status": "ready",
                    "storeMode": state.hot_store.mode(),
                    "mysqlConnected": state.mysql_sink.is_some()
                }
            })),
        )
            .into_response()
    } else {
        (
            StatusCode::SERVICE_UNAVAILABLE,
            Json(json!({
                "code": 503,
                "data": {
                    "status": "not_ready",
                    "errors": errors
                }
            })),
        )
            .into_response()
    }
}

/// `GET /metrics` 标准 Prometheus text/plain 指标输出。
async fn metrics(State(state): State<Arc<AppState>>) -> Response {
    let stats = state.hot_store.stats();
    let mut out = String::with_capacity(1024);

    out.push_str("# HELP sw_iot_ingest_total 按协议统计的成功接入遥测报文总数\n");
    out.push_str("# TYPE sw_iot_ingest_total counter\n");
    for p in ALL_PROTOCOLS {
        let count = state.protocol_metrics.get(p).ingest;
        out.push_str(&format!(
            "sw_iot_ingest_total{{protocol=\"{p}\"}} {count}\n"
        ));
    }

    out.push_str("# HELP sw_iot_dropped_total 因异步批处理背压或关闭丢弃的报文总数\n");
    out.push_str("# TYPE sw_iot_dropped_total counter\n");
    out.push_str(&format!(
        "sw_iot_dropped_total {}\n",
        state.pipeline.dropped_total()
    ));

    out.push_str("# HELP sw_iot_auth_rejected_total 鉴权与令牌校验拒绝总数\n");
    out.push_str("# TYPE sw_iot_auth_rejected_total counter\n");
    out.push_str(&format!(
        "sw_iot_auth_rejected_total {}\n",
        state.total_auth_rejected()
    ));

    out.push_str("# HELP sw_iot_shadow_count 当前已知设备影子数量\n");
    out.push_str("# TYPE sw_iot_shadow_count gauge\n");
    out.push_str(&format!("sw_iot_shadow_count {}\n", stats.shadow_count));

    out.push_str("# HELP sw_iot_stream_total 写入热流的遥测报文总数\n");
    out.push_str("# TYPE sw_iot_stream_total counter\n");
    out.push_str(&format!("sw_iot_stream_total {}\n", stats.stream_total));

    out.push_str("# HELP sw_iot_replay_rejected_total nonce 防重放拒绝总数\n");
    out.push_str("# TYPE sw_iot_replay_rejected_total counter\n");
    out.push_str(&format!(
        "sw_iot_replay_rejected_total {}\n",
        stats.replay_rejected
    ));

    (
        StatusCode::OK,
        [(
            header::CONTENT_TYPE,
            "text/plain; version=0.0.4; charset=utf-8",
        )],
        out,
    )
        .into_response()
}

/// 构造用于 HMAC 验签的遥测主题。
fn resolve_item_topic(item: &HttpIngestItem) -> Option<String> {
    if let Some(t) = item.topic.as_deref().map(str::trim).filter(|s| !s.is_empty()) {
        return Some(t.to_string());
    }
    let plant = item.plant_code.as_deref()?.trim();
    let product = item.product_key.as_deref()?.trim();
    let code = item.device_code.as_deref()?.trim();
    if plant.is_empty() || product.is_empty() || code.is_empty() {
        return None;
    }
    Some(format!("sw/v1/{plant}/{product}/{code}/telemetry"))
}

/// 校验单条 HTTP 上报报文的鉴权声明与防重放 nonce。
async fn verify_http_item_auth(
    state: &AppState,
    raw_value: &Value,
    item: &HttpIngestItem,
    now_ms: i64,
) -> Result<(), (StatusCode, String)> {
    let has_auth = raw_value.get("auth").is_some();
    if has_auth {
        let Some(topic) = resolve_item_topic(item) else {
            state.record_extra_auth_rejected();
            return Err((
                StatusCode::UNAUTHORIZED,
                "携带 auth 签名时必须提供合法 topic 或厂站/产品/设备三元组".to_string(),
            ));
        };
        let payload = serde_json::to_vec(raw_value).map_err(|e| {
            state.record_extra_auth_rejected();
            (StatusCode::BAD_REQUEST, format!("序列化上报条目失败: {e}"))
        })?;
        let mut nonce_info: Option<(String, String, i64)> = None;
        let verify_res = state.auth_cache.verify_telemetry(
            &topic,
            &payload,
            now_ms,
            state.config.auth_mode,
            |dev, nonce, exp_ms| {
                nonce_info = Some((dev.to_string(), nonce.to_string(), exp_ms));
                true
            },
        );
        if let Err(err) = verify_res {
            return Err((
                StatusCode::UNAUTHORIZED,
                format!("鉴权失败({}): {err}", err.reason()),
            ));
        }
        if let Some((dev, nonce, exp_ms)) = nonce_info {
            let ttl_secs = ((exp_ms.saturating_sub(now_ms)).max(1000) / 1000) as u64;
            match state.hot_store.claim_nonce(&dev, &nonce, ttl_secs).await {
                Ok(true) => {}
                Ok(false) => {
                    state.record_extra_auth_rejected();
                    return Err((
                        StatusCode::UNAUTHORIZED,
                        format!("鉴权失败({}): 检测到重放 nonce", AuthError::AuthReplay.reason()),
                    ));
                }
                Err(e) => {
                    warn!("HTTP nonce 查重失败({dev}): {e}");
                    return Err((
                        StatusCode::INTERNAL_SERVER_ERROR,
                        format!("nonce 防重放存储异常: {e}"),
                    ));
                }
            }
        }
        return Ok(());
    }

    // 无 auth 字段：enforce 模式一律拒绝；compat 模式放行未预置设备或已注册设备的无签名报文
    if state.config.auth_mode == AuthMode::Enforce {
        state.record_extra_auth_rejected();
        return Err((
            StatusCode::UNAUTHORIZED,
            format!("鉴权失败({}): 缺少 auth 签名", AuthError::AuthMissing.reason()),
        ));
    }

    // compat 模式：若已注册且提供了主题，仍执行三元组一致性检查
    if let Some(topic) = resolve_item_topic(item) {
        let payload = serde_json::to_vec(raw_value).unwrap_or_default();
        match state.auth_cache.verify_telemetry(
            &topic,
            &payload,
            now_ms,
            AuthMode::Compat,
            |_, _, _| true,
        ) {
            Ok(_) => {}
            Err(AuthError::DeviceUnknown) => {
                // Compat 模式放行未预置设备时，抵消 auth_cache 内部对 DeviceUnknown 的拒签计数
                state.record_compat_unknown_accepted();
            }
            Err(err) => {
                return Err((
                    StatusCode::UNAUTHORIZED,
                    format!("鉴权失败({}): {err}", err.reason()),
                ));
            }
        }
    }

    Ok(())
}

/// `POST /ingest/v1/http` 批量或单条标准遥测 HTTP 上报。
async fn ingest_http(
    State(state): State<Arc<AppState>>,
    Json(body): Json<Value>,
) -> Response {
    let raw_items: Vec<Value> = if let Some(arr) = body.get("items").and_then(Value::as_array) {
        arr.clone()
    } else if body.is_object() {
        vec![body]
    } else {
        state.protocol_metrics.record_rejected(ProtocolKind::Http);
        return (
            StatusCode::BAD_REQUEST,
            Json(json!({ "code": 400, "error": "请求体必须为 JSON 对象或包含 items 数组" })),
        )
            .into_response();
    };

    if raw_items.is_empty() {
        return (
            StatusCode::OK,
            Json(json!({ "code": 0, "accepted": 0, "samples": 0, "results": [] })),
        )
            .into_response();
    }

    let now_ms = Utc::now().timestamp_millis();
    let mut results = Vec::with_capacity(raw_items.len());
    let mut total_samples = 0usize;

    for raw in &raw_items {
        let item: HttpIngestItem = match serde_json::from_value(raw.clone()) {
            Ok(v) => v,
            Err(e) => {
                state.protocol_metrics.record_rejected(ProtocolKind::Http);
                return (
                    StatusCode::BAD_REQUEST,
                    Json(json!({ "code": 400, "error": format!("遥测 JSON 格式非法: {e}") })),
                )
                    .into_response();
            }
        };

        if let Err((status, msg)) = verify_http_item_auth(&state, raw, &item, now_ms).await {
            state.protocol_metrics.record_rejected(ProtocolKind::Http);
            return (
                status,
                Json(json!({ "code": status.as_u16(), "error": msg })),
            )
                .into_response();
        }

        let packet = match item.to_telemetry(now_ms) {
            Ok(p) => p,
            Err(e) => {
                state.protocol_metrics.record_rejected(ProtocolKind::Http);
                return (
                    StatusCode::BAD_REQUEST,
                    Json(json!({ "code": 400, "error": format!("遥测报文解析失败: {e}") })),
                )
                    .into_response();
            }
        };

        let device_code = packet.device_code.clone();
        match state.ingest_packet(packet).await {
            Ok((_shadow, samples)) => {
                let mut quality = BTreeMap::new();
                for s in &samples {
                    quality.insert(s.prop_code.clone(), s.q.as_i8());
                }
                let sample_count = samples.len();
                total_samples += sample_count;
                results.push(json!({
                    "deviceCode": device_code,
                    "sampleCount": sample_count,
                    "quality": quality
                }));
            }
            Err(e) => {
                state.protocol_metrics.record_rejected(ProtocolKind::Http);
                return (
                    StatusCode::INTERNAL_SERVER_ERROR,
                    Json(json!({ "code": 500, "error": e })),
                )
                    .into_response();
            }
        }
    }

    (
        StatusCode::OK,
        Json(json!({
            "code": 0,
            "accepted": results.len(),
            "samples": total_samples,
            "results": results
        })),
    )
        .into_response()
}

/// `GET /internal/v1/status` 平台运行状态快照（字段名与 Go 客户端对齐）。
async fn internal_status(headers: HeaderMap, State(state): State<Arc<AppState>>) -> Response {
    if let Some(resp) = ensure_internal_auth(&headers, &state) {
        return resp;
    }
    let stats = state.hot_store.stats();
    let protocols = state.protocol_metrics.snapshot_map();

    (
        StatusCode::OK,
        Json(json!({
            "mode": "rust-iot-platform",
            "storeMode": stats.mode,
            "mysqlConnected": state.mysql_sink.is_some(),
            "mqttConnected": state.mqtt_connected.load(Ordering::Relaxed),
            "shadowCount": stats.shadow_count,
            "onlineCount": stats.online_count,
            "streamTotal": stats.stream_total,
            "droppedTotal": state.pipeline.dropped_total(),
            "replayRejected": stats.replay_rejected,
            "authCacheHits": state.auth_cache.cache_hits(),
            "authRejected": state.total_auth_rejected(),
            "protocols": protocols
        })),
    )
        .into_response()
}

/// `GET /internal/v1/devices/{code}/shadow` 查询设备热影子。
async fn internal_get_shadow(
    headers: HeaderMap,
    Path(code): Path<String>,
    State(state): State<Arc<AppState>>,
) -> Response {
    if let Some(resp) = ensure_internal_auth(&headers, &state) {
        return resp;
    }
    match state.hot_store.get_shadow(&code).await {
        Ok(Some(shadow)) => (StatusCode::OK, Json(shadow)).into_response(),
        Ok(None) => (
            StatusCode::NOT_FOUND,
            Json(json!({ "code": 404, "error": format!("未找到设备影子: {code}") })),
        )
            .into_response(),
        Err(e) => (
            StatusCode::INTERNAL_SERVER_ERROR,
            Json(json!({ "code": 500, "error": format!("查询设备影子失败: {e}") })),
        )
            .into_response(),
    }
}

/// `PUT /internal/v1/devices/{code}/desired` 合并更新设备期望值并返回最新影子。
async fn internal_put_desired(
    headers: HeaderMap,
    Path(code): Path<String>,
    State(state): State<Arc<AppState>>,
    Json(desired): Json<BTreeMap<String, Value>>,
) -> Response {
    if let Some(resp) = ensure_internal_auth(&headers, &state) {
        return resp;
    }
    match state.hot_store.update_desired(&code, &desired).await {
        Ok(shadow) => (StatusCode::OK, Json(shadow)).into_response(),
        Err(e) => (
            StatusCode::BAD_REQUEST,
            Json(json!({ "code": 400, "error": format!("更新设备 desired 失败: {e}") })),
        )
            .into_response(),
    }
}

/// 与 Go 侧 `iotPlatformPublishCommand` 对齐的下行命令请求载荷。
#[derive(Debug, Clone, Deserialize, Serialize)]
struct PublishCommandPayload {
    #[serde(default, alias = "commandId")]
    command_id: Option<String>,
    #[serde(default, alias = "orderId")]
    order_id: Option<String>,
    #[serde(default)]
    source: Option<String>,
    #[serde(default, alias = "plantId")]
    plant_id: Option<u64>,
    #[serde(default, alias = "plantCode")]
    plant_code: Option<String>,
    #[serde(default, alias = "targetType")]
    target_type: Option<String>,
    #[serde(default, alias = "targetId")]
    target_id: Option<u64>,
    #[serde(default, alias = "targetName")]
    target_name: Option<String>,
    #[serde(default, alias = "productKey")]
    product_key: Option<String>,
    #[serde(default, alias = "deviceCode")]
    device_code: Option<String>,
    #[serde(default, alias = "pointCode")]
    point_code: Option<String>,
    #[serde(default)]
    action: Option<String>,
    #[serde(default)]
    parameters: BTreeMap<String, Value>,
    #[serde(default, alias = "issuedBy")]
    issued_by: Option<String>,
    #[serde(default, alias = "issuedAt")]
    issued_at: Option<String>,
    #[serde(default, alias = "timeoutSeconds")]
    timeout_seconds: Option<u64>,
}

/// `POST /internal/v1/commands` 受理下行调度命令并同步影子或发布 MQTT。
async fn internal_post_command(
    headers: HeaderMap,
    State(state): State<Arc<AppState>>,
    Json(req): Json<PublishCommandPayload>,
) -> Response {
    if let Some(resp) = ensure_internal_auth(&headers, &state) {
        return resp;
    }

    let command_id = req
        .command_id
        .as_deref()
        .map(str::trim)
        .filter(|s| !s.is_empty())
        .map(ToOwned::to_owned)
        .unwrap_or_else(|| Uuid::new_v4().to_string());

    let device_code = req
        .device_code
        .as_deref()
        .map(str::trim)
        .filter(|s| !s.is_empty())
        .map(ToOwned::to_owned);

    // 同步写入设备影子 desired（留存最近命令及参数）
    if let Some(code) = &device_code {
        let mut desired_patch = BTreeMap::new();
        desired_patch.insert(
            "lastCommand".to_string(),
            json!({
                "commandId": command_id,
                "action": req.action,
                "pointCode": req.point_code,
                "parameters": req.parameters,
                "issuedBy": req.issued_by,
                "issuedAt": req.issued_at,
                "timeoutSeconds": req.timeout_seconds
            }),
        );
        if let Some(point_code) = req
            .point_code
            .as_deref()
            .map(str::trim)
            .filter(|s| !s.is_empty())
        {
            if let Some(val) = req.parameters.get("value") {
                desired_patch.insert(point_code.to_string(), val.clone());
            }
        }
        if let Err(e) = state.hot_store.update_desired(code, &desired_patch).await {
            warn!("命令同步设备影子失败({code}): {e}");
        }
    }

    // 若已连接 MQTT，异步发布至 sw/v1/{plant}/{product}/{device}/command
    let mut channel = "shadow";
    if state.mqtt_connected.load(Ordering::Relaxed) {
        let client_opt = state.mqtt_client.read().await.clone();
        if let (Some(client), Some(code)) = (client_opt, device_code.as_deref()) {
            let plant = req
                .plant_code
                .as_deref()
                .map(str::trim)
                .filter(|s| !s.is_empty())
                .unwrap_or("GROUP");
            let product = req
                .product_key
                .as_deref()
                .map(str::trim)
                .filter(|s| !s.is_empty())
                .unwrap_or("default");
            let topic = format!("sw/v1/{plant}/{product}/{code}/command");
            let mut outbound = req.clone();
            outbound.command_id = Some(command_id.clone());
            if let Ok(payload) = serde_json::to_vec(&outbound) {
                channel = "mqtt";
                tokio::spawn(async move {
                    if let Err(e) = client.publish(topic, QoS::AtLeastOnce, false, payload).await {
                        warn!("MQTT 下行命令发布失败: {e}");
                    }
                });
            }
        }
    }

    let record = crate::state::CommandRecord {
        command_id: command_id.clone(),
        order_id: req.order_id,
        source: req.source,
        plant_id: req.plant_id,
        plant_code: req.plant_code,
        target_type: req.target_type,
        target_id: req.target_id,
        target_name: req.target_name,
        product_key: req.product_key,
        device_code,
        point_code: req.point_code,
        action: req.action,
        parameters: req.parameters,
        issued_by: req.issued_by,
        issued_at: req.issued_at,
        timeout_seconds: req.timeout_seconds,
        status: "accepted".to_string(),
        channel: channel.to_string(),
        accepted_at_ms: Utc::now().timestamp_millis(),
    };
    state.commands.insert(command_id.clone(), record);

    (
        StatusCode::OK,
        Json(json!({
            "commandId": command_id,
            "status": "accepted",
            "channel": channel
        })),
    )
        .into_response()
}
