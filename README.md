# Sentinel API

API REST em Go para gerenciamento de usuários SSH e V2Ray/Xray em servidores Linux, com monitoramento em tempo real, cronjobs automáticos e recursos do sistema.

## Índice

- [Requisitos](#requisitos)
- [Instalação](#instalação)
- [Configuração](#configuração)
- [Autenticação](#autenticação)
- [Rate Limiting](#rate-limiting)
- [Referência da API](#referência-da-api)
  - [Health Check](#health-check)
  - [Monitoramento](#monitoramento)
  - [Usuários Unificados (/user)](#usuários-unificados-user)
  - [Cota de tráfego no VTProxy](#cota-de-tráfego-no-vtproxy)
  - [Retrocompatibilidade (/ssh_user e /v2ray_user)](#retrocompatibilidade-ssh_user-e-v2ray_user)
  - [Estrutura no Sistema (/etc/passwd e /etc/shadow)](#estrutura-no-sistema-etcpasswd-e-etcshadow)
- [Schemas](#schemas)
- [Códigos de Erro](#códigos-de-erro)
- [Exemplos com cURL](#exemplos-com-curl)
- [Coleção Postman](#coleção-postman)
- [Build](#build)
- [Segurança](#segurança)

---

## Requisitos

| Requisito | Versão |
|-----------|--------|
| Go | 1.21+ |
| OS (deploy) | Linux (amd64 ou arm64) |
| V2Ray/Xray | Qualquer versão com config JSON |

## Instalação

```bash
git clone https://github.com/TelksBr/Sentinel-Api.git
cd Sentinel-Api
go mod tidy
```

## Configuração

### Variável de Ambiente Obrigatória

```bash
export API_SENTINEL_KEY="sua-chave-secreta"
```

### Iniciar Servidor

```bash
# Porta padrão (8080)
./api-v2

# Porta customizada via flag
./api-v2 -port 3000

# Porta customizada via argumento posicional (retrocompatível)
./api-v2 3000

# Com TLS
./api-v2 -port 443 -tls-cert /path/cert.pem -tls-key /path/key.pem
```

### Flags Disponíveis

| Flag | Tipo | Padrão | Descrição |
|------|------|--------|-----------|
| `-port` | int | `8080` | Porta do servidor HTTP |
| `-tls-cert` | string | `""` | Caminho para certificado TLS |
| `-tls-key` | string | `""` | Caminho para chave privada TLS |

---

## Autenticação

Todas as rotas protegidas exigem o header `Authorization` com token Bearer:

```
Authorization: Bearer <API_SENTINEL_KEY>
```

**Rotas públicas** (sem autenticação):
- `GET /` — Health check e versão da API
- `GET /version` — Versão da API
- `GET /onlines` — Contadores de usuários online
- `GET /system/resources` — Recursos do sistema (CPU/RAM)

## Rate Limiting

Todas as rotas possuem rate limiting global de **60 requisições por minuto por IP**.

Quando excedido, retorna `429 Too Many Requests`:

```json
{
  "error": true,
  "message": "Rate limit excedido. Tente novamente mais tarde."
}
```

---

## Referência da API

**Base URL:** `http://localhost:8080`

### Health Check e Versão

#### `GET /`

Verifica se a API está ativa e retorna o status acompanhado da versão instalada.

**Autenticação:** Não

**Resposta `200`:**
```json
{
  "message": "🟢 API running !",
  "version": "1.0.0"
}
```

#### `GET /version`

Retorna apenas o número da versão da API.

**Autenticação:** Não

**Resposta `200`:**
```json
{
  "version": "1.0.0"
}
```

---

### Monitoramento

#### `GET /onlines`

Retorna contadores de usuários SSH, Xray/V2Ray e VTproxy online. SSH vem do monitor SSH; as sessões Xray/V2Ray vêm exclusivamente dos túneis `xray/*` ou `v2ray/*` em `proxy-server --onlines-json` do VTProxy. Se o VTProxy ou sua consulta JSON não estiver disponível, `v2ray_users` retorna `0`; não há fallback para leitura dos access logs. Os dados ficam em cache por até 10 segundos.

**Autenticação:** Não

**Resposta `200`:**
```json
{
  "ssh_users": 5,
  "v2ray_users": 12,
  "VTproxy": 3,
  "total_users": 20
}
```

---

#### `GET /users/online`

Retorna lista detalhada de SSH, sessões Xray/V2Ray e VTproxy. A lista V2Ray é derivada dos túneis ativos cujo serviço começa com `xray/` ou `v2ray/` no detalhe do `proxy-server --onlines-json`. Se a consulta do VTProxy falhar, a lista e a contagem V2Ray ficam vazias/zero. A lista VTproxy contém conexões não classificadas como Xray/V2Ray.

**Autenticação:** Sim

**Resposta `200`:**
```json
{
  "ssh_users": [
    { "username": "usuario1" }
  ],
  "v2ray_users": [
    {
      "email": "v2ray_550e8400@gmail.com",
      "uuid": "550e8400-e29b-41d4-a716-446655440000",
      "last_connection": "2025-01-15T10:30:00Z"
    }
  ],
  "VTproxy": [
    { "username": "joao", "connections": 2 },
    { "username": "maria", "connections": 1 }
  ],
  "total_ssh": 1,
  "total_v2ray": 1,
  "total_vtproxy": 2,
  "total_users": 4
}
```

---

#### `GET /system/resources`

Retorna uso de CPU e memória RAM do servidor. Lê diretamente de `/proc/meminfo` e `/proc/stat`.

**Autenticação:** Não

**Resposta `200`:**
```json
{
  "memory": {
    "total": 16777216,
    "available": 8388608,
    "used": 8388608,
    "free": 4194304,
    "usage_percent": 50.0
  },
  "cpu": {
    "usage_percent": 15.5,
    "user": 1234,
    "nice": 56,
    "system": 789,
    "idle": 45678,
    "iowait": 123,
    "irq": 45,
    "softirq": 67,
    "steal": 0
  }
}
```

> Valores de memória em **KB**. CPU calculado com duas leituras separadas para precisão.

---

### Usuários Unificados (/user)

A API unifica a gestão de contas SSH, V2Ray-only e Híbridas (SSH + V2Ray), persistindo todas as informações diretamente no `/etc/passwd` e `/etc/shadow`.

- **SSH-Only**: Conta tradicional com hash SHA-512 em `/etc/shadow` e shell de túnel (`/bin/false` ou `/bin/bash`).
- **V2Ray-Only**: Não recebe senha SSH no payload; usa hash aleatório não travado no shadow para compatibilidade com o VTProxy e shell `/usr/sbin/nologin`. Seu UUID é armazenado como `uuid=<UUID>` no GECOS do `/etc/passwd`.
- **Híbrido (SSH + V2Ray)**: Possui acesso SSH funcional com senha e UUID associado no campo GECOS (`uuid=<UUID>,limit=N`).
- **Validade coordenada**: a conta Linux expira pelo `/etc/shadow`; quando há Xray/V2Ray ativo e `config.json` detectado, a validade e o ciclo de vida do UUID também são sincronizados no JSON. O Xray/V2Ray recebe reload, com restart apenas como fallback. O VTProxy lê/remove a conta Unix sem reinicialização.
- **Identificação Flexível**: Endpoints que recebem `:username` (como PUT, disable, enable, delete) aceitam transparentemente tanto o **nome do usuário** quanto o **UUID**.

---

#### Consumo por usuário (Sentinel 2.0.27 + VTProxy 2.3.88)

A resposta autenticada de `GET /users/online` passa a incluir `proxy_version` e `traffic`, além dos campos de online existentes. `traffic.users` inclui também contas offline e ilimitadas. Os contadores são strings decimais para preservar a precisão em PHP/JavaScript.

```json
{
  "proxy_version": "2.3.88",
  "traffic": {
    "schema_version": 1,
    "available": true,
    "sampled_at": "2026-12-27T12:00:00Z",
    "users": {
      "cliente1": {"used_bytes": "5368709120", "limit_bytes": "0"}
    }
  }
}
```

`used_bytes` é o consumo acumulado de upload + download no ledger do proxy; `limit_bytes=0` indica conta ilimitada. A Sentinel repassa o snapshot do daemon, sem somar sessões e sem reconstruir dados por logs. A consulta mantém o cache de até 10 s, e `sampled_at` informa quando o proxy produziu os números.

Daemon anterior à versão 2.3.88, falha de consulta ou fallback sem telemetria: o campo `traffic` fica ausente. `available=false` indica falha do ledger. Nenhum desses casos equivale a consumo zero. O painel deve habilitar as funções somente com Sentinel >= 2.0.27, proxy >= 2.3.88 e schema 1 confirmado; para configurar cota, exigir também disponibilidade.

A coleta de contas ilimitadas começa com esta versão do proxy; histórico não registrado antes dela não é recuperável. O core nativo amostra contadores em 250 ms e pode registrar ultrapassagem do teto entre amostras. Persistência em lotes de 1 s e no encerramento normal; uma queda abrupta pode perder o último lote. Cada VPS tem consumo e cota próprios. Renovar não reinicia contadores.

#### Cota de tráfego no VTProxy

O campo opcional `traffic_limit_bytes` integra a Sentinel ao controle de tráfego do proxy. Ele é aceito em `POST /user`, `POST /user/test`, `PUT /user/:username` e seus aliases SSH/V2Ray, inclusive na criação legada `POST /v2ray_user`. Contas SSH, V2Ray-only e híbridas usam o mesmo formato no GECOS do `/etc/passwd`:

```text
uuid=550e8400-e29b-41d4-a716-446655440000,limit=2,traffic_limit_bytes=1073741824
```

- A cota soma upload e download por usuário, compartilhada pelas conexões e pelos protocolos autenticados que usam o controle de cota do VTProxy; não representa velocidade em Mbps.
- `1073741824` bytes = 1 GiB. O valor deve ser um inteiro entre 0 e 9223372036854775807; valores negativos, fracionários ou strings são rejeitados.
- Campo omitido (ou `null`): conta nova sem cota; conta existente mantém a cota anterior, inclusive ao ser recriada por POST. `0`: remove a cota. Valor positivo: define o teto acumulado.
- Alterar senha, validade, UUID ou limite de conexões preserva a cota. O VTProxy detecta a mudança pelo seu monitoramento do passwd, sem restart.
- Clientes JavaScript devem enviar um inteiro exato no JSON: acima de `Number.MAX_SAFE_INTEGER` (9007199254740991), evite conversão por `Number`, que pode arredondar a cota. Strings numéricas não são aceitas pela API.
- A Sentinel configura o teto; a contabilização persistente e o bloqueio ao atingir a cota ficam no VTProxy. O ledger padrão é `/var/lib/vtproxy/xray-traffic-usage.json`, configurável no proxy. Atualizar/renovar a conta não zera esse consumo e não inicia um novo ciclo mensal.
- Esta integração controla o motor VTProxy que lê o passwd. Ela não adiciona fiscalização de tráfego ao Xray/V2Ray externo gerenciado por `config.json` ou SQLite.

Exemplo de criação com cota de 1 GiB:

```http
POST /user
Content-Type: application/json

[{"username":"cliente1","password":"senha123456","validate":30,"limit":2,"traffic_limit_bytes":1073741824}]
```

Para alterar somente a cota, envie `{"traffic_limit_bytes":2147483648}` em `PUT /user/cliente1` (2 GiB acumulados); para removê-la, envie `{"traffic_limit_bytes":0}`. O mesmo campo funciona em testes, tanto em objeto único quanto em array.

---

#### `POST /user` *(ou alias `POST /ssh_user`)*

Cria um ou mais usuários (SSH, V2Ray-only ou Híbridos) no sistema Linux.

**Autenticação:** Sim

**Request Body** — `application/json` — Array de objetos:

| Campo | Tipo | Obrigatório | Validação | Descrição |
|-------|------|-------------|-----------|-----------|
| `username` | string | Sim | 3-32 chars, alfanumérico | Nome do usuário Linux |
| `password` | string | Opcional* | min 4 chars | Senha (*obrigatório para SSH e Híbrido; omitido em V2Ray-only) |
| `uuid` | string | Opcional* | UUID v4 | Identificador V2Ray (*obrigatório para V2Ray-only e Híbrido) |
| `validate` | int | Sim | min 1 | Dias de validade (gravado no `/etc/shadow`) |
| `limit` | int | Não | min 0 | Limite de conexões simultâneas (0 = ilimitado) |
| `traffic_limit_bytes` | int64 | Não | min 0 | Cota acumulada de upload + download em bytes no VTProxy (0 = ilimitado) |
| `is_test` | bool | Não | — | Se é usuário temporário |
| `time` | int | Não | min 0 | Horas para remoção automática |

**Exemplo de Request (criando SSH, V2Ray-only e Híbrido em lote):**
```json
[
  {
    "username": "usuario_ssh",
    "password": "senha123456",
    "limit": 2,
    "traffic_limit_bytes": 1073741824,
    "validate": 30
  },
  {
    "username": "cliente_v2ray",
    "uuid": "550e8400-e29b-41d4-a716-446655440000",
    "validate": 30
  },
  {
    "username": "cliente_hibrido",
    "password": "senha123456",
    "uuid": "6ba7b810-9dad-11d1-80b4-00c04fd430c8",
    "limit": 3,
    "validate": 60
  }
]
```

**Resposta `200`:**
```json
{
  "error": false,
  "message": "All users created successfully",
  "details": [
    { "username": "usuario_ssh", "success": true, "message": "User created successfully" },
    { "username": "cliente_v2ray", "success": true, "message": "User created successfully" },
    { "username": "cliente_hibrido", "success": true, "message": "User created successfully" }
  ]
}
```

---

#### `POST /user/test` *(ou alias `POST /ssh_user/test` ou `POST /v2ray/test`)*

Cria um usuário temporário (SSH, V2Ray-only ou Híbrido) com agendamento automático de remoção no cronjob interno.

**Autenticação:** Sim

**Request Body:**

| Campo | Tipo | Obrigatório | Validação | Descrição |
|-------|------|-------------|-----------|-----------|
| `username` | string | Sim | 3-32 chars, alfanumérico | Nome do usuário |
| `password` | string | Opcional | min 4 chars | Senha (se omitido com `uuid`, cria V2Ray-only) |
| `uuid` | string | Opcional | UUID v4 | Identificador V2Ray |
| `time` | int | Sim | min 1, máx 72 | Horas até remoção automática |
| `limit` | int | Não | min 0 | Limite de conexões (padrão 0 = ilimitado) |
| `traffic_limit_bytes` | int64 | Não | min 0 | Cota acumulada de upload + download em bytes no VTProxy (0 = ilimitado) |

**Request:**
```json
{
  "username": "teste1",
  "uuid": "550e8400-e29b-41d4-a716-446655440000",
  "time": 2,
  "limit": 1,
  "traffic_limit_bytes": 104857600
}
```

**Resposta `200`:**
```json
{
  "error": false,
  "message": "User created successfully",
  "details": [
    { "username": "teste1", "success": true, "message": "User created successfully" }
  ]
}
```

---

#### `PUT /user/:username` *(ou alias `PUT /ssh_user/:username` ou `PUT /v2ray_user/:uuid`)*

Atualiza senha, validade, limite de conexões simultâneas, cota de tráfego e/ou UUID de um usuário. Aceita qualquer combinação dos campos na mesma requisição.

> **Dica:** O parâmetro da rota aceita tanto o **nome de usuário** quanto o **UUID**!

**Autenticação:** Sim

**Path params:** `username` — nome do usuário Linux ou UUID v4

**Request Body:**

| Campo | Tipo | Obrigatório | Validação | Descrição |
|-------|------|-------------|-----------|-----------|
| `password` | string | Não | min 4 chars | Nova senha (atualiza hash no `/etc/shadow`) |
| `validate` | int | Não | min 1 | Novos dias de validade (atualiza expiração no `/etc/shadow`) |
| `limit` | int | Não | min 0 | Limite de conexões (preserva UUID no GECOS) |
| `traffic_limit_bytes` | int64 | Não | min 0 | Cota acumulada de upload + download em bytes no VTProxy (0 = ilimitado) |
| `uuid` | string | Não | UUID v4 | Novo UUID (preserva limite no GECOS) |

**Exemplo (atualizando validade por UUID):**
`PUT /user/550e8400-e29b-41d4-a716-446655440000`
```json
{ "validate": 60 }
```

**Resposta `200`:**
```json
{
  "username": "cliente_v2ray",
  "success": true,
  "message": "Expiration date updated successfully"
}
```

**Exemplo (atualizando múltiplos campos por username):**
`PUT /user/usuario1`
```json
{ "password": "nova_senha123", "validate": 90, "limit": 3 }
```

**Resposta `200`:**
```json
{
  "username": "usuario1",
  "success": true,
  "details": [
    { "username": "usuario1", "success": true, "message": "Password updated successfully" },
    { "username": "usuario1", "success": true, "message": "Expiration date updated successfully" },
    { "username": "usuario1", "success": true, "message": "Connection limit updated successfully" }
  ]
}
```

---

#### `PUT /user/disable/:username` *(alias `/ssh_user/disable/:username`; descontinuado)*

Esta rota está descontinuada e retorna `410 Gone`. O alias legado `/v2ray_user/disable/:uuid` continua operando diretamente no JSON/SQLite V2Ray, sem atualizar a conta Unix; para contas consumidas por autenticação via `/etc/passwd`, não use essa rota como substituta do bloqueio unificado.

**Autenticação:** Sim

**Resposta `410`:**
```json
{ "username": "usuario1", "success": false, "message": "Rota descontinuada: a desativação de usuários foi descontinuada e não deve ser utilizada" }
```

---

#### `PUT /user/enable/:username` *(alias `/ssh_user/enable/:username`)*

Reabilita a conta Unix. Aceita username ou UUID. O alias legado `/v2ray_user/enable/:uuid` atua somente no JSON/SQLite V2Ray e não é o mesmo fluxo.

**Autenticação:** Sim

**Request Body (opcional):**

| Campo | Tipo | Obrigatório | Validação | Descrição |
|-------|------|-------------|-----------|-----------|
| `days` | int | Não | min 1 | Dias de validade ao reabilitar |

**Resposta `200`:**
```json
{ "username": "usuario1", "success": true, "message": "User enabled successfully" }
```

---

#### `POST /user/delete` *(ou alias `POST /ssh_user/delete` ou `POST /v2ray_user/delete`)*

Deleta um ou mais usuários (encerra processos ativos e remove do sistema). A lista pode conter **nomes de usuário**, **UUIDs**, ou uma combinação de ambos.

**Autenticação:** Sim

**Request Body** — Array de strings (usernames e/ou UUIDs) ou objeto `{"uuids": [...]}`:
```json
["usuario1", "550e8400-e29b-41d4-a716-446655440000"]
```

**Resposta `200`:**
```json
{
  "error": false,
  "message": "All users deleted successfully",
  "details": [
    { "username": "usuario1", "success": true, "message": "User deleted successfully" },
    { "username": "cliente_v2ray", "success": true, "message": "User deleted successfully" }
  ]
}
```

---

#### `POST /user/delete_expired` *(ou alias `POST /ssh_user/delete_expired`)*

Deleta todos os usuários expirados do servidor (calculado diretamente a partir de `/etc/shadow`), removendo contas SSH e V2Ray expiradas de forma unificada.

**Autenticação:** Sim

**Resposta `200`:**
```json
{
  "error": false,
  "message": "2 usuário(s) expirado(s) deletado(s) com sucesso",
  "details": [
    { "username": "usuario1", "success": true, "message": "User deleted successfully (expired)" },
    { "username": "cliente_v2ray", "success": true, "message": "User deleted successfully (expired)" }
  ],
  "total_before": 15,
  "total_deleted": 2,
  "total_after": 13
}
```

---

#### `POST /user/delete_all` *(alias `/ssh_user/delete_all`)*

Deleta todos os usuários criados no servidor (exceto contas reservadas do sistema).

**Autenticação:** Sim

**Request Body:** Nenhum

**Resposta `200`:**
```json
{
  "error": false,
  "message": "All users deleted successfully",
  "details": [...],
  "total_before": 10,
  "total_deleted": 10,
  "total_after": 0
}
```

---

### Retrocompatibilidade (/ssh_user e /v2ray_user)

Para manter compatibilidade de rotas e payloads com painéis existentes, com diferenças de comportamento indicadas abaixo:

1. **Rotas `/ssh_user/*`**:
   - Mapeadas diretamente para os handlers unificados.
   - Suportam as mesmas funcionalidades de `/user`.

2. **Rotas `/v2ray_user/*`**:
   - `POST /v2ray_user`: aceita o payload clássico (`[{"uuid": "...", "expiration_date": "...", "traffic_limit_bytes": 1073741824}]`) e cria a conta no `/etc/passwd` e `/etc/shadow`; a cota é opcional. Se um Xray/V2Ray estiver ativo com JSON configurado, também grava o cliente no JSON.
   - `PUT /v2ray_user/:uuid`: resolve o UUID para a conta Unix e aceita os mesmos campos de `PUT /user/:username`, inclusive `traffic_limit_bytes` (ex.: `{"traffic_limit_bytes":1073741824}`).
   - `PUT /v2ray_user/disable/:uuid` e `PUT /v2ray_user/enable/:uuid`: mantêm os handlers legados que alteram o JSON/SQLite V2Ray; não alteram `/etc/passwd` nem `/etc/shadow`.
   - `POST /v2ray_user/delete`: aceita `{"uuids": [...]}` ou array de strings e remove os usuários do Linux.
   - `POST /v2ray_user/delete_all`: remove apenas contas Unix associadas a UUIDs, preservando contas SSH-only.

---

### Estrutura no Sistema (/etc/passwd e /etc/shadow)

Toda a persistência é mantida de forma nativa no Linux:

#### Formato do `/etc/passwd`

O campo GECOS (5º campo) guarda o UUID, o limite de conexões e a cota opcional em bytes de forma interoperável:

| Tipo de Conta | Exemplo em `/etc/passwd` | Shell | Acesso SSH |
|---------------|--------------------------|-------|------------|
| **SSH-Only** | `user1:x:1001:1001:limit=2,traffic_limit_bytes=1073741824:/nonexistent:/bin/false` | `/bin/false` | Sim (com senha) |
| **V2Ray-Only** | `client2:x:1002:1002:uuid=550e8400-e29b-41d4-a716-446655440000,traffic_limit_bytes=1073741824:/nonexistent:/usr/sbin/nologin` | `/usr/sbin/nologin` | Não (sem shell) |
| **Híbrido** | `client3:x:1003:1003:uuid=550e8400-e29b-41d4-a716-446655440000,limit=3,traffic_limit_bytes=1073741824:/nonexistent:/bin/false` | `/bin/false` | Sim (SSH + V2Ray) |

#### Formato do `/etc/shadow`

A validade da conta é gravada no 8º campo do `/etc/shadow` (dias desde 01/01/1970). Para contas V2Ray-only, a API gera um hash SHA-512 aleatório não travado, sem fornecer senha SSH ao cliente; isso evita que o VTProxy rejeite a conta como travada. O shell é `/usr/sbin/nologin`.

---

## Schemas

### OnlineUsersResponse

```json
{
  "ssh_users": "int",
  "v2ray_users": "int",
  "VTproxy": "int",
  "total_users": "int"
}
```

### DetailedUsersResponse

```json
{
  "ssh_users": ["SSHUserOnline"],
  "v2ray_users": ["V2RayUserOnline"],
  "VTproxy": ["VTProxyUserOnline"],
  "total_ssh": "int",
  "total_v2ray": "int",
  "total_vtproxy": "int",
  "total_users": "int"
}
```

### UserResponse (ou SSHUserResponse)

```json
{
  "username": "string",
  "success": "boolean",
  "message": "string"
}
```

### UserCreateResponse (ou SSHUserCreateResponse)

```json
{
  "error": "boolean",
  "message": "string",
  "details": ["UserResponse"],
  "total_before": "int (opcional)",
  "total_deleted": "int (opcional)",
  "total_after": "int (opcional)"
}
```

### V2RayUserResponse

```json
{
  "uuid": "string (UUID v4)",
  "email": "string",
  "expiration_date": "string (ISO 8601)",
  "success": "boolean",
  "message": "string"
}
```

### V2RayUserCreateResponse

```json
{
  "error": "boolean",
  "message": "string",
  "users": ["V2RayUserResponse"],
  "total_before": "int (opcional)",
  "total_deleted": "int (opcional)",
  "total_after": "int (opcional)"
}
```

### ErrorResponse

```json
{
  "error": true,
  "message": "string"
}
```

### ValidationErrorResponse

```json
{
  "error": true,
  "message": "string",
  "details": [
    {
      "field": "string",
      "tag": "string",
      "value": "string",
      "message": "string"
    }
  ]
}
```

---

## Códigos de Erro

| HTTP | Cenário | Exemplo de `message` |
|------|---------|----------------------|
| `200` | Sucesso | `All users created successfully` |
| `200` | Sucesso parcial (`error: true`) | `Some users failed to be created` |
| `400` | Validação / dados inválidos | `Dados de usuário inválidos` |
| `400` | Usuário não encontrado | `User not found` |
| `400` | Username reservado | `Reserved username cannot be used: root` |
| `401` | Token ausente | `Token de autorização não fornecido` |
| `401` | Token inválido | `Token de autorização inválido` |
| `429` | Rate limit excedido | `Rate limit excedido. Tente novamente mais tarde.` |

> **Nota:** Operações em lote (create, delete) retornam `200` mesmo com falhas parciais. O campo `error: true` indica que nem todas as operações tiveram sucesso. Verifique `details[].success` individualmente.

---

## Exemplos com cURL

### Criar usuários em lote (SSH, V2Ray-Only e Híbrido)

```bash
curl -X POST http://localhost:8080/user \
  -H "Authorization: Bearer SUA_CHAVE" \
  -H "Content-Type: application/json" \
  -d '[
    {"username":"joao_ssh","password":"senha123","limit":2,"validate":30},
    {"username":"maria_v2ray","uuid":"550e8400-e29b-41d4-a716-446655440000","validate":30},
    {"username":"pedro_hibrido","password":"senha456","uuid":"6ba7b810-9dad-11d1-80b4-00c04fd430c8","limit":3,"validate":60}
  ]'
```

### Atualizar usuário por Username (senha, validade e limite)

```bash
curl -X PUT http://localhost:8080/user/joao_ssh \
  -H "Authorization: Bearer SUA_CHAVE" \
  -H "Content-Type: application/json" \
  -d '{"password":"nova_senha","validate":60,"limit":3}'
```

### Atualizar validade por UUID

```bash
curl -X PUT http://localhost:8080/user/550e8400-e29b-41d4-a716-446655440000 \
  -H "Authorization: Bearer SUA_CHAVE" \
  -H "Content-Type: application/json" \
  -d '{"validate":90}'
```

### Deletar usuários (misturando Usernames e UUIDs)

```bash
curl -X POST http://localhost:8080/user/delete \
  -H "Authorization: Bearer SUA_CHAVE" \
  -H "Content-Type: application/json" \
  -d '["joao_ssh", "550e8400-e29b-41d4-a716-446655440000"]'
```

### Deletar usuários expirados

```bash
curl -X POST http://localhost:8080/user/delete_expired \
  -H "Authorization: Bearer SUA_CHAVE"
```

### Ver usuários online

```bash
curl http://localhost:8080/onlines
```

### Ver recursos do sistema

```bash
curl http://localhost:8080/system/resources
```

---

## Coleção Postman

Importe [postman_collection.json](postman_collection.json) no Postman e configure as variáveis da coleção:

| Variável | Valor |
|----------|-------|
| `baseUrl` | URL da Sentinel API, sem barra final (ex.: `http://localhost:8080`) |
| `apiKey` | Chave configurada no servidor; as requisições protegidas usam `Authorization: Bearer {{apiKey}}` |

A coleção inclui exemplos com `traffic_limit_bytes` na criação unificada, nos testes e nos payloads legados SSH/V2Ray. O lote unificado demonstra cota positiva, zero explícito e campo omitido. Na pasta **Usuários Unificados (/user)**, há requisições para definir 2 GiB, remover a cota, definir por UUID e usar os aliases SSH/V2Ray.

Execute primeiro a criação da conta correspondente e depois a atualização desejada. As requisições alteram contas reais no servidor indicado por `baseUrl`; importar a coleção apenas carrega os exemplos. As cotas somam upload e download e não reiniciam o consumo já registrado pelo VTProxy.

---

## Build

### Desenvolvimento

```bash
go run ./cmd/api
```

### Produção (Linux)

```bash
# x64
GOOS=linux GOARCH=amd64 go build -ldflags="-s -w" -o build/api-v2_x64 ./cmd/api

# ARM64
GOOS=linux GOARCH=arm64 go build -ldflags="-s -w" -o build/api-v2_arm64 ./cmd/api

# Estático (sem dependências)
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -a -installsuffix cgo -ldflags="-s -w" -o build/api-v2_static ./cmd/api
```

### Via Makefile

```bash
make build-x64     # Linux x64
make build-arm64   # Linux ARM64
make build-all     # Todas as plataformas
make build-static  # Binário estático
make test          # Testes
```

### Testes

```bash
go test ./...
```

---

## Segurança

- **Autenticação** via Bearer token com comparação constant-time (imune a timing attacks)
- **Contas V2Ray-Only isoladas**: Sem senha (`!` no shadow) e shell `/usr/sbin/nologin`, impedindo autenticação ou shell interativo
- **Rate limiting** global: 60 req/min por IP
- **Sanitização** de usernames com validação POSIX (proteção contra command injection)
- **Nomes reservados** bloqueados (root, admin, sshd, www-data, etc.)
- **Sem execução via shell**: Comandos usam `exec.Command` direto com argumentos isolados
- **Operações atômicas**: Leitura e escrita direta em `/etc/passwd` e `/etc/shadow` com lock de escrita seguro
- **TLS nativo** disponível via flags de certificado

---

## Estrutura do Projeto

```
cmd/api/main.go              # Entrypoint da aplicação
internal/
  handlers/                  # Controllers HTTP (Gin)
    ssh_handlers.go          # Handlers unificados de usuários (/user e aliases)
    monitor_handlers.go      # Handlers de monitoramento de sistema e onlines
    error_handlers.go        # Handler de erros de validação
  services/                  # Lógica de negócio
    ssh_service.go           # Gestão de usuários unificados (SSH, V2Ray e Híbridos)
    monitor_service.go       # Monitoramento em tempo real (RAM, CPU, Onlines)
    interfaces.go            # Interfaces dos serviços
  middleware/
    auth.go                  # Autenticação Bearer token
    ratelimit.go             # Rate limiting por IP
  models/                    # Structs e validação
    user.go                  # Modelos unificados (/user)
    ssh_user.go              # Modelos e aliases SSH
    v2ray_user.go            # Modelos V2Ray legados
    monitor.go               # Modelos de monitoramento
    response.go              # Respostas padronizadas
  routes/routes.go           # Definição e montagem de rotas (/user, /ssh_user, etc.)
  cron/                      # Cronjobs em background
    cronjob_service.go       # Agendamento e limpeza de expirados via /etc/shadow
    cronjob_models.go        # Modelos de tarefas cronjob
  utils/
    unix_store.go            # Persistência direta em /etc/passwd e /etc/shadow
    ssh_utils.go             # Utilitários de processos e sistema
```

## Cronjobs Automáticos

| Job | Intervalo | Descrição |
|-----|-----------|-----------|
| Remoção de testes | 5 min | Remove usuários temporários com tempo expirado |
| Remoção de expirados | 5 min | Remove clientes expirados do JSON V2Ray ativo e contas Unix expiradas no `/etc/shadow` |

---

## Licença

MIT

## Reiniciar o consumo no VTProxy

A partir da Sentinel 2.0.28 e VTProxy 2.3.90, envie POST /user/:username/traffic/reset com a mesma autenticação de PUT /user/:username. O corpo JSON contém operation_id com 32 dígitos hexadecimais minúsculos. Exemplo: `{"operation_id":"cc6ff3c40f82416faaf36957e1427eb5"}`. Gere um identificador novo por ação e reutilize-o em todas as tentativas da mesma ação. HTTP 200 confirma success=true e devolve operation_id. HTTP 503 indica ausência de confirmação do daemon em /run/proxy.sock. Repita com o mesmo ID, inclusive depois de reiniciar. Alterar traffic_limit_bytes via PUT preserva o consumo. O painel solicita o reset separadamente ao renovar.
