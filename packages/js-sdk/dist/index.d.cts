type Json = string | number | boolean | null | {
    [key: string]: Json | undefined;
} | Json[];
interface CreateClientOptions {
    /** API origin, e.g. http://127.0.0.1:8080 */
    url: string;
    /** Bearer API key; optional when endUserToken is supplied */
    apiKey?: string;
    /** End-user session token; takes precedence over apiKey */
    endUserToken?: string;
    /** Project UUID */
    projectId: string;
    /** Default database id for sql/collection helpers */
    databaseId?: string;
    /** Inject custom fetch (tests / polyfill) */
    fetch?: typeof fetch;
    /** Extra headers on every request */
    headers?: Record<string, string>;
}
interface DatabaseInfo {
    id: string;
    name?: string;
    status?: string;
    kind?: string;
    /** collection（默认，含存量库）或 sql */
    data_model?: 'collection' | 'sql';
    [key: string]: unknown;
}
/** SQL query response — rows are positional arrays matching columns. */
interface QueryResult {
    columns: string[];
    rows: unknown[][];
    row_count: number;
    duration_ms?: number;
    request_id?: string;
    [key: string]: unknown;
}
interface ExecuteResult {
    rows_affected: number;
    last_insert_id?: number | null;
    durability?: string;
    duration_ms?: number;
    request_id?: string;
    [key: string]: unknown;
}
interface BatchResultItem {
    index: number;
    rows_affected?: number;
    last_insert_id?: number | null;
    duration_ms?: number;
    error_code?: string;
    error_message?: string;
}
interface BatchResult {
    results: BatchResultItem[];
    durability?: string;
    duration_ms?: number;
    request_id?: string;
    error?: {
        failed_index: number;
        code: string;
        message: string;
    };
    [key: string]: unknown;
}
interface BatchStatement {
    sql: string;
    args?: unknown[];
}
interface S3ObjectMeta {
    key: string;
    size?: number;
    lastModified?: string;
    etag?: string;
    content_type?: string;
    [key: string]: unknown;
}
/** 站点发布状态；`mode` 由服务端按 sites 配置返回（path | subdomain）。 */
interface S3SiteInfo {
    baseUrl?: string;
    publishable: boolean;
    reason?: string;
    mode?: 'path' | 'subdomain';
}
/** 一条公开路径。 */
interface S3PublicPath {
    path: string;
    kind: string;
    publicUrl?: string;
}
/** GET /s3/public 的响应。 */
interface S3PublicState {
    site: S3SiteInfo;
    paths: S3PublicPath[];
}
/** PUT /s3/public 的响应。 */
interface S3PublicUpdateResult {
    public: boolean;
    publicUrl?: string;
    publicInherited?: string;
}

type HttpMethod = 'GET' | 'POST' | 'PUT' | 'DELETE' | 'PATCH';
interface HttpClient {
    readonly baseUrl: string;
    readonly projectId: string;
    request<T = unknown>(method: HttpMethod, path: string, opts?: {
        query?: Record<string, string | number | boolean | undefined | null>;
        body?: unknown;
        formData?: FormData;
        headers?: Record<string, string>;
    }): Promise<T>;
    requestRaw(method: HttpMethod, path: string, opts?: {
        query?: Record<string, string | number | boolean | undefined | null>;
        body?: BodyInit;
        headers?: Record<string, string>;
    }): Promise<Response>;
}

interface CreateDatabaseInput {
    name: string;
    data_model?: 'collection' | 'sql';
    init_sql?: string;
}
interface SchemaColumn {
    name: string;
    type: string;
    nullable?: boolean;
}
interface SchemaTable {
    name: string;
    columns: SchemaColumn[];
}
interface DatabaseSchema {
    tables: SchemaTable[];
}
interface AddColumnInput {
    table: string;
    name: string;
    type: string;
    nullable?: boolean;
}
interface DatabasesApi {
    list(opts?: {
        limit?: number;
        cursor?: string;
    }): Promise<{
        databases: DatabaseInfo[];
        next_cursor?: string;
    }>;
    get(databaseId: string): Promise<DatabaseInfo>;
    create(input: CreateDatabaseInput): Promise<DatabaseInfo>;
    remove(databaseId: string): Promise<DatabaseInfo | void>;
    schema(databaseId: string): Promise<DatabaseSchema>;
    createTable(databaseId: string, table: SchemaTable): Promise<SchemaTable>;
    addColumn(databaseId: string, column: AddColumnInput): Promise<SchemaColumn>;
}

interface SqlApi {
    query(sql: string, args?: unknown[], opts?: {
        maxRows?: number;
    }): Promise<QueryResult>;
    execute(sql: string, args?: unknown[]): Promise<ExecuteResult>;
    batch(statements: BatchStatement[], opts?: {
        transactional?: boolean;
    }): Promise<BatchResult>;
}

interface DocumentRecord {
    id: string;
    created_at: string;
    updated_at: string;
    data: Record<string, Json>;
}
interface DocumentList {
    rows: Record<string, unknown>[];
    items: DocumentRecord[];
    next_cursor?: string;
    total?: number;
    request_id?: string;
}
interface ListDocumentsOptions {
    limit?: number;
    cursor?: string;
    offset?: number;
    sort?: string;
    filter?: string;
    fields?: string[];
    count?: boolean;
}
interface CollectionField {
    name: string;
    type: 'text' | 'number' | 'bool' | 'date' | 'email' | 'url' | 'select' | 'json';
    required?: boolean;
    unique?: boolean;
    default?: Json;
    options?: {
        min?: number | string;
        max?: number | string;
        pattern?: string;
        values?: string[];
        max_select?: number;
        max_size?: number;
        only_int?: boolean;
        except_domains?: string[];
        only_domains?: string[];
    };
    hidden?: boolean;
    readonly?: boolean;
}
interface CollectionSchema {
    id?: string;
    project_id?: string;
    name: string;
    schema_mode?: 'json' | 'view';
    view_query?: string;
    fields: CollectionField[];
}
interface ViewDryRunResult {
    columns: string[];
    fields: CollectionField[];
    items: DocumentRecord[];
    scanned: number;
}
interface CollectionInfo {
    name: string;
    field_count: number;
    document_count: number;
    registered: boolean;
}
interface CollectionList {
    collections: string[];
    items: CollectionInfo[];
}
interface SchemaDryRunResult {
    invalid: {
        id: string;
        field: string;
        reason: string;
    }[];
    scanned: number;
    truncated: boolean;
}
interface ImportCollectionOptions {
    body: BodyInit;
    format: 'csv' | 'ndjson';
    dryRun?: boolean;
}
interface ImportCollectionResult {
    dry_run: boolean;
    scanned: number;
    imported: number;
}
interface ExportCollectionOptions {
    format: 'csv' | 'ndjson';
    filter?: string;
    sort?: string;
    fields?: string[];
}
interface CollectionApi {
    list(options?: ListDocumentsOptions): Promise<DocumentList>;
    import(options: ImportCollectionOptions): Promise<ImportCollectionResult>;
    export(options: ExportCollectionOptions): Promise<Response>;
    get(id: string): Promise<DocumentRecord>;
    insert(doc: Record<string, Json | undefined>): Promise<Record<string, unknown>>;
    update(id: string, doc: Record<string, Json | undefined>): Promise<Record<string, unknown>>;
    patch(id: string, doc: Record<string, Json | undefined>): Promise<Record<string, unknown>>;
    batch(documents: Record<string, Json | undefined>[]): Promise<{
        items: DocumentRecord[];
    }>;
    remove(id: string): Promise<void>;
    truncate(): Promise<void>;
    getSchema(): Promise<CollectionSchema>;
    putSchema(schema: CollectionSchema): Promise<CollectionSchema>;
    dryRunSchema(schema: CollectionSchema): Promise<SchemaDryRunResult>;
    dryRunView(query: string): Promise<ViewDryRunResult>;
    deleteSchema(): Promise<void>;
}
interface CollectionsApi {
    list(): Promise<CollectionList>;
    create(name: string): Promise<void>;
    collection(name: string): CollectionApi;
}

type UploadBody = Blob | File | ArrayBuffer | Uint8Array | string;
interface StorageApi {
    list(opts?: {
        prefix?: string;
        refresh?: boolean;
    }): Promise<S3ObjectMeta[]>;
    upload(key: string, body: UploadBody, opts?: {
        contentType?: string;
        filename?: string;
    }): Promise<S3ObjectMeta>;
    remove(key: string): Promise<{
        ok?: boolean;
    }>;
    presign(key: string): Promise<{
        url: string;
    }>;
    /** 站点状态；`mode` 为 path 或 subdomain。 */
    getSite(): Promise<S3SiteInfo>;
    /** 站点状态 + 已公开路径列表。 */
    listPublic(): Promise<S3PublicState>;
    /** 设置单条文件 / 文件夹的外部访问；委托主体只允许 web/ 文件夹。 */
    setPublic(input: {
        key: string;
        kind: 'file' | 'folder';
        public: boolean;
    }): Promise<S3PublicUpdateResult>;
}

interface SandboxInfo {
    id: string;
    project_id: string;
    name: string;
    cloud_name: string;
    source: string;
    image: string;
    cpus: number;
    memory_mib: number;
    network: string;
    idle_timeout_s: number;
    max_duration_s: number;
    status: string;
    created_at: string;
    started_at: string | null;
    last_active_at: string | null;
    expires_at: string | null;
}
interface SandboxCapabilities {
    available: boolean;
    backend: string;
    images: string[];
    default_image: string;
    cpus_max: number;
    memory_mib_max: number;
    exec_timeout_max_s: number;
    max_file_bytes: number;
    max_output_bytes: number;
    max_per_project: number;
    network_options: string[];
}
interface SandboxCreateInput {
    name?: string;
    image?: string;
    cpus?: number;
    memory_mib?: number;
    network?: 'none';
    idle_timeout_s?: number;
    start?: boolean;
}
interface SandboxUpdateInput {
    name?: string;
    idle_timeout_s?: number;
}
interface SandboxExecInput {
    command?: string;
    cmd?: string;
    args?: string[];
    cwd?: string;
    env?: Record<string, string>;
    timeout_s?: number;
}
interface SandboxExecResult {
    exit_code: number;
    stdout: string;
    stderr: string;
    stdout_truncated: boolean;
    stderr_truncated: boolean;
    timed_out: boolean;
    duration_ms: number;
    status: string;
    sandbox_id?: string;
}
interface SandboxFileEntry {
    name: string;
    path: string;
    kind: string;
    size: number;
}
interface SandboxFileContent {
    content: string;
    encoding: 'utf8' | 'base64';
    truncated: boolean;
}
interface SandboxRunInput extends SandboxExecInput {
    image?: string;
    files?: Array<{
        path: string;
        content: string;
    }>;
    keep?: boolean;
}
interface SandboxListOptions {
    status?: string;
    source?: string;
    limit?: number;
    cursor?: string;
}
/** One page of sandboxes, newest first. `next_cursor` is absent on the last page. */
interface SandboxPage {
    sandboxes: SandboxInfo[];
    next_cursor?: string;
}
interface SandboxesApi {
    capabilities(): Promise<SandboxCapabilities>;
    list(opts?: SandboxListOptions): Promise<SandboxInfo[]>;
    listPage(opts?: SandboxListOptions): Promise<SandboxPage>;
    create(input: SandboxCreateInput, idempotencyKey?: string): Promise<SandboxInfo>;
    get(id: string, refresh?: boolean): Promise<SandboxInfo>;
    update(id: string, input: SandboxUpdateInput): Promise<SandboxInfo>;
    delete(id: string): Promise<void>;
    start(id: string): Promise<SandboxInfo>;
    stop(id: string): Promise<SandboxInfo>;
    exec(id: string, input: SandboxExecInput): Promise<SandboxExecResult>;
    run(input: SandboxRunInput): Promise<SandboxExecResult>;
    files: {
        list(id: string, path?: string): Promise<SandboxFileEntry[]>;
        read(id: string, path: string): Promise<SandboxFileContent>;
        write(id: string, path: string, content: string): Promise<void>;
        remove(id: string, path: string): Promise<void>;
    };
}

interface KvApi {
    exec(argv: string[]): Promise<unknown>;
}

interface FunctionInfo {
    id: string;
    name: string;
    file: string;
    description?: string;
    active_version?: number;
    latest_version?: number;
    published?: boolean;
    exports?: string[];
    source?: string;
    created_at?: string;
    updated_at?: string;
}
interface FunctionList {
    functions: FunctionInfo[];
}
interface FunctionVersion {
    version: number;
    exports?: string[];
    note?: string;
    created_at?: string;
    active?: boolean;
    source?: string;
}
interface FunctionVersionList {
    versions: FunctionVersion[];
}
interface FunctionActivationResult {
    active_version: number;
}
interface FunctionRunResult {
    ok?: boolean;
    status_code?: number;
    duration_ms?: number;
    version?: number;
    active_version?: number;
    function_name?: string;
    data?: unknown;
    error?: string;
    [key: string]: unknown;
}
interface FunctionVersionsApi {
    list(name: string): Promise<FunctionVersionList>;
    get(name: string, version: string | number): Promise<FunctionVersion>;
    create(name: string, source: string, note: string, opts?: {
        activate?: boolean;
    }): Promise<FunctionVersion>;
    activate(name: string, version: string | number): Promise<FunctionActivationResult>;
}
interface FunctionsApi {
    list(): Promise<FunctionList>;
    get(name: string): Promise<FunctionInfo>;
    create(name: string, source: string, description: string, opts?: {
        activate?: boolean;
    }): Promise<FunctionInfo>;
    update(name: string, description: string): Promise<FunctionInfo>;
    remove(name: string): Promise<void>;
    versions: FunctionVersionsApi;
    test(name: string, version: string | number, exportName: string, body?: unknown): Promise<FunctionRunResult>;
    invoke(name: string, exportName: string, body?: unknown): Promise<FunctionRunResult>;
}

interface CronJobInput {
    name?: string;
    description?: string;
    schedule_kind?: string;
    cron_expr?: string;
    interval_seconds?: number;
    run_at?: string;
    func_file?: string;
    func_export?: string;
    input_json?: string;
    enabled?: boolean;
}
interface CronJob extends CronJobInput {
    id: string;
    project_id?: string;
    target_kind?: string;
    target_missing?: boolean;
    created_at?: string;
    updated_at?: string;
}
interface CronJobList {
    jobs: CronJob[];
}
interface CronRun {
    id: string;
    cron_job_id?: string;
    status?: string;
    started_at?: string;
    finished_at?: string;
    duration_ms?: number;
    error?: string;
    [key: string]: unknown;
}
interface CronRunList {
    runs: CronRun[];
}
interface CronTriggerResult {
    triggered: boolean;
}
interface CronJobsApi {
    list(): Promise<CronJobList>;
    get(id: string): Promise<CronJob>;
    create(input: CronJobInput): Promise<CronJob>;
    update(id: string, input: CronJobInput): Promise<CronJob>;
    remove(id: string): Promise<void>;
    runs(id: string): Promise<CronRunList>;
    trigger(id: string): Promise<CronTriggerResult>;
}

interface FunctionTrigger {
    id?: string;
    project_id?: string;
    kind: string;
    target: string;
    events: string[];
    func_file: string;
    func_export: string;
    filter?: string;
    enabled: boolean;
    created_at?: string;
    updated_at?: string;
}
interface FunctionTriggerList {
    items: FunctionTrigger[];
}
interface TriggersApi {
    list(): Promise<FunctionTriggerList>;
    create(input: FunctionTrigger): Promise<FunctionTrigger>;
    update(id: string, patch: Partial<FunctionTrigger>): Promise<FunctionTrigger>;
    remove(id: string): Promise<void>;
    invoke(id: string, body: Record<string, unknown>): Promise<void>;
}

interface LogEvent {
    id?: string;
    time?: string;
    level?: string;
    message?: string;
    [key: string]: unknown;
}
interface LogEventList {
    events: LogEvent[];
}
interface LogStatsResult {
    items: Record<string, unknown>[];
}
interface LogRetention {
    scope: string;
    keep_days: number;
}
interface LogSearchOptions {
    level?: string;
    q?: string;
    limit?: number;
    from?: Date;
    to?: Date;
}
interface LogStatsOptions {
    groupBy?: string;
    from?: Date;
    to?: Date;
}
interface LogsApi {
    search(opts?: LogSearchOptions): Promise<LogEventList>;
    stats(opts?: LogStatsOptions): Promise<LogStatsResult>;
    getRetention(): Promise<LogRetention>;
    setRetention(days: number): Promise<LogRetention>;
}

interface Backup {
    id: string;
    project_id?: string;
    size_bytes?: number;
    sha256?: string;
    engine?: string;
    format_version?: number;
    status?: string;
    created_at?: string;
    expires_at?: string;
}
interface BackupList {
    items: Backup[];
}
interface BackupsApi {
    list(): Promise<BackupList>;
    create(): Promise<Backup>;
    remove(id: string): Promise<void>;
    restore(id: string): Promise<void>;
}

interface MigrationTableStatus {
    name: string;
    present: boolean;
}
interface MigrationStatus {
    format_version: number;
    ready: boolean;
    expected: number;
    present: number;
    missing: string[];
    tables: MigrationTableStatus[];
}
interface MigrationPlan {
    format_version: number;
    pending: string[];
    statements: string[];
}
interface MigrationsApi {
    status(): Promise<MigrationStatus>;
    plan(): Promise<MigrationPlan>;
}

interface Project {
    id: string;
    name: string;
    engine?: string;
    tenant_id?: string;
    personal?: boolean;
    created_at?: string;
    [key: string]: unknown;
}
interface ProjectList {
    projects: Project[];
}
interface CreateProjectInput {
    name: string;
    engine?: 'duckdb' | 'sqlite';
    id?: string;
}
interface ProjectsApi {
    list(): Promise<ProjectList>;
    create(input: CreateProjectInput): Promise<Project>;
}

interface APIKey {
    id: string;
    permissions: string[];
    secret?: string;
    created_at?: string;
}
interface APIKeyList {
    keys: APIKey[];
}
interface APIKeysApi {
    list(): Promise<APIKeyList>;
    create(permissions: string[]): Promise<APIKey>;
    revoke(id: string): Promise<void>;
}

interface User {
    id: string;
    username: string;
    password?: string;
    role?: string;
    display_name?: string;
    email?: string;
    status?: string;
    created_at?: string;
    updated_at?: string;
    [key: string]: unknown;
}
interface UserList {
    users: User[];
    next_cursor?: string;
}
interface UserInput {
    username?: string;
    password?: string;
    role?: string;
    display_name?: string;
    email?: string;
    status?: string;
}
interface UsersApi {
    list(opts?: {
        limit?: number;
        cursor?: string;
    }): Promise<UserList>;
    get(id: string): Promise<User>;
    create(input: UserInput): Promise<User>;
    update(id: string, input: UserInput): Promise<User>;
    remove(id: string): Promise<void>;
}

interface Settings {
    [key: string]: unknown;
}
interface QuotaSnapshot {
    llm_allowed: boolean;
    database_allowed: boolean;
    [key: string]: unknown;
}
interface AuditEntry {
    id: string;
    kind?: string;
    status?: string;
    created_at?: string;
    [key: string]: unknown;
}
interface AuditList {
    operations: AuditEntry[];
    limit: number;
}
interface SettingsApi {
    getSettings(): Promise<Settings>;
    putSettings(settings: Settings): Promise<Settings>;
    getQuota(): Promise<QuotaSnapshot>;
    listAudit(opts?: {
        limit?: number;
    }): Promise<AuditList>;
}

interface EndUserAuthProvider {
    name: string;
    display_name: string;
}
interface EndUserAuthMethods {
    password: {
        enabled: boolean;
    };
    oauth2: {
        enabled: boolean;
        providers: EndUserAuthProvider[];
    };
}
interface EndUser {
    id: string;
    project_id?: string;
    sub?: string;
    display_name?: string;
    email?: string;
}
interface EndUserSession {
    token: string;
    expires_in: number;
    provider: string;
    is_new: boolean;
    user: EndUser;
}
interface OAuth2StartResult {
    provider: string;
    auth_url: string;
    state: string;
    expires_in: number;
}
interface OAuth2ExchangeInput {
    loginCode: string;
    state: string;
}
interface OAuth2Options {
    returnUrl: string;
}
interface EndUserSessionStore {
    save(session: EndUserSession): void;
    get(): EndUserSession | null;
    clear(): void;
    isExpired(session?: EndUserSession | null): boolean;
}
interface EndUsersOAuth2Api {
    start(provider: string, options: OAuth2Options): Promise<OAuth2StartResult>;
    exchange(input: OAuth2ExchangeInput): Promise<EndUserSession>;
    signInWithPopup(provider: string, options: OAuth2Options): Promise<EndUserSession>;
    completeRedirect(): Promise<EndUserSession | null>;
}
interface EndUsersApi {
    authMethods(): Promise<EndUserAuthMethods>;
    me(): Promise<EndUser>;
    oauth2: EndUsersOAuth2Api;
    session: EndUserSessionStore;
}

interface DatabaseRef {
    readonly id: string;
    sql: SqlApi;
    collections: CollectionsApi;
    collection(name: string): CollectionApi;
}
interface SimpleBaseClient {
    readonly projectId: string;
    readonly url: string;
    databases: DatabasesApi;
    storage: StorageApi;
    sandboxes: SandboxesApi;
    kv: KvApi;
    functions: FunctionsApi;
    cronJobs: CronJobsApi;
    triggers: TriggersApi;
    logs: LogsApi;
    backups: BackupsApi;
    migrations: MigrationsApi;
    projects: ProjectsApi;
    apiKeys: APIKeysApi;
    users: UsersApi;
    settings: SettingsApi;
    endUsers: EndUsersApi;
    asEndUser(session: EndUserSession): SimpleBaseClient;
    /** Default-database SQL helpers (requires databaseId in createClient or .database()) */
    sql: SqlApi;
    collections: CollectionsApi;
    collection(name: string): CollectionApi;
    database(id: string): DatabaseRef;
    raw: {
        request: HttpClient['request'];
    };
}
declare function createClient(opts: CreateClientOptions): SimpleBaseClient;

declare class SimpleBaseError extends Error {
    readonly status: number;
    readonly code: string;
    readonly requestId?: string;
    readonly details?: unknown;
    constructor(opts: {
        message: string;
        status: number;
        code: string;
        requestId?: string;
        details?: unknown;
    });
}

export { type APIKey, type APIKeyList, type APIKeysApi, type AddColumnInput, type AuditEntry, type AuditList, type Backup, type BackupList, type BackupsApi, type BatchResult, type BatchResultItem, type BatchStatement, type CollectionApi, type CollectionField, type CollectionInfo, type CollectionList, type CollectionSchema, type CollectionsApi, type CreateClientOptions, type CreateDatabaseInput, type CreateProjectInput, type CronJob, type CronJobInput, type CronJobList, type CronJobsApi, type CronRun, type CronRunList, type CronTriggerResult, type DatabaseInfo, type DatabaseRef, type DatabaseSchema, type DatabasesApi, type DocumentList, type DocumentRecord, type EndUser, type EndUserAuthMethods, type EndUserAuthProvider, type EndUserSession, type EndUserSessionStore, type EndUsersApi, type EndUsersOAuth2Api, type ExecuteResult, type ExportCollectionOptions, type FunctionActivationResult, type FunctionInfo, type FunctionList, type FunctionRunResult, type FunctionTrigger, type FunctionTriggerList, type FunctionVersion, type FunctionVersionList, type FunctionVersionsApi, type FunctionsApi, type ImportCollectionOptions, type ImportCollectionResult, type Json, type KvApi, type ListDocumentsOptions, type LogEvent, type LogEventList, type LogRetention, type LogSearchOptions, type LogStatsOptions, type LogStatsResult, type LogsApi, type MigrationPlan, type MigrationStatus, type MigrationTableStatus, type MigrationsApi, type OAuth2ExchangeInput, type OAuth2Options, type OAuth2StartResult, type Project, type ProjectList, type ProjectsApi, type QueryResult, type QuotaSnapshot, type S3ObjectMeta, type S3PublicPath, type S3PublicState, type S3PublicUpdateResult, type S3SiteInfo, type SandboxCapabilities, type SandboxCreateInput, type SandboxExecInput, type SandboxExecResult, type SandboxFileContent, type SandboxFileEntry, type SandboxInfo, type SandboxRunInput, type SandboxUpdateInput, type SandboxesApi, type SchemaColumn, type SchemaDryRunResult, type SchemaTable, type Settings, type SettingsApi, type SimpleBaseClient, SimpleBaseError, type SqlApi, type StorageApi, type TriggersApi, type UploadBody, type User, type UserInput, type UserList, type UsersApi, type ViewDryRunResult, createClient };
