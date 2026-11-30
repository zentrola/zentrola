# Knowledge base

[English](knowledge-base.md) | [简体中文](knowledge-base.zh-CN.md)

Administrators maintain knowledge bases in the Admin Web as "knowledge base → category → article / file". Zentrola parses, chunks, and embeds the content with an embedding model, and provides hybrid search that combines vector search with keyword search. Administrators can search on the **Search test** page. After a knowledge base is granted to a group, members and applications in that group can also search it through the API with their Access Key, or through the knowledge base skill of the Zentrola plugin (see section 9).

Before deploying, make sure the database has the required extensions and the original-file directory is mounted correctly. See [Required PostgreSQL extensions](operations.md#required-postgresql-extensions) and [Knowledge base file storage](operations.md#knowledge-base-file-storage).

## 1. Prepare an embedding model

Knowledge bases call an embedding model through a provider. Configure the following first:

1. On the **Providers** page, add a provider that uses an API key and is OpenAI compatible, and configure its credential. Embedding requests are sent to the provider's `/embeddings` endpoint.
2. On the **Models** page, create a model with **Model type** set to **Embedding**, and fill in the following from the model's official documentation:
   - **Dimensions**: the default output dimensions of the model.
   - **Supports custom dimensions**: check this when the model accepts the `dimensions` parameter.
   - **Max input tokens**: the maximum tokens per input. The maximum chunk length of a knowledge base cannot exceed it.
3. Map the model on the provider and enable the model.

An embedding model **can be served by only one provider** and has no failover: all vectors in a knowledge base must come from the same model, and switching providers would mix inconsistent vectors. Adding a mapping for an embedding model that another provider already serves is rejected with `EMBEDDING_MODEL_SINGLE_PROVIDER`. When the provider fails, the processing worker retries the same provider with backoff and never switches to another one.

Once a knowledge base uses an embedding model, the following operations are rejected with `EMBEDDING_MODEL_IN_USE`, so that stored vectors stay consistent with the model that produced them:

- Disabling or deleting the model, or changing its code, type, dimensions, custom-dimension support, or max input tokens. The name, remark, publisher, and input types can still be changed.
- Removing the model's mapping from a provider, changing the mapping's upstream model code, or deleting a provider that maps the model. Changing priorities and disabling the provider are not restricted.

To replace the model, switch the knowledge base to another model in its **Vector settings** (see section 7). The original model can be changed or deleted only after every knowledge base using it has switched away or been deleted.

Model synchronization does not create embedding models whose specifications are unknown; create them manually. Embedding models are not listed by the gateway's `GET /v1/models` and cannot be used with chat endpoints. Clients can call them directly through `POST /v1/embeddings`; see [Client configuration](client-configuration.md).

## 2. Create a knowledge base

On the **Knowledge bases** page, click **New knowledge base** and fill in:

| Field | Description |
| --- | --- |
| Name | Up to 128 bytes, unique among knowledge bases that are not deleted. |
| Description | Optional, up to 2000 bytes. |
| Embedding model | Only enabled embedding models served by exactly one provider can be selected. |
| Rerank model | Optional. Select an enabled rerank model mapped to a provider with an OpenAI-compatible endpoint and an enabled API key credential (subscription credentials do not support reranking), or leave it as **None**. The embedding and rerank models may use different providers. The rerank provider must support `POST /rerank` with `model`, `query`, `documents`, and `top_n`, and return `results` with `index` and `relevance_score`. This is a provider compatibility protocol, not an OpenAI official rerank API. Qwen (DashScope) endpoints ending in `/compatible-mode/v1` do not serve that path, so requests are sent to `/compatible-api/v1/reranks` on the same host instead, which uses the same request and response format. |
| Relevance threshold | Defaults to `0.5`; `0.01` to `2` with at most two decimals. Vector candidates whose cosine distance exceeds it are filtered out during search; keyword matches are not affected. Lower values are stricter, so unrelated questions are more likely to return no results. Distance ranges differ between embedding models, so tune it on the **Search test** page by comparing each result's vector distance. |
| Dimensions | `1` to `2000`, and no more than the model's default dimensions. When the model does not support custom dimensions, only the default is allowed. Fewer dimensions use less storage and may slightly reduce search quality. |
| Chunking | In tokens: target `400`, maximum `800`, and overlap `50` by default. Values range from `50` to `8000`; the target cannot exceed the maximum, the overlap must be less than the target, and the maximum cannot exceed the model's max input tokens. |

The list shows the embedding model, chunking parameters, and the number of articles, files, chunks, and failed items. A knowledge base has three states:

| State | Meaning |
| --- | --- |
| Ready | Searchable; new content is processed automatically. |
| Reprocessing | All content is being reprocessed after a vector settings change, and the list shows progress. Search works but results are incomplete, and the knowledge base cannot be disabled. |
| Disabled | Not searchable and new content is not processed. Existing content is kept and resumes when re-enabled. Vector settings cannot be changed while disabled. |

**Edit** changes the name, description, optional rerank model, and relevance threshold. Changing the rerank model or the threshold takes effect on the next search without reprocessing content or changing stored vectors. A rerank model used by a knowledge base cannot be disabled, deleted, or have its code or type changed until the knowledge base switches away from it. Deleting a knowledge base permanently removes all its categories, articles, files, chunks, and original files. Usage records and operation logs are kept.

## 3. Categories

Articles and files share one category tree, which can be maintained on the left side of both the **Articles** and **Files** pages:

- Up to 3 levels. When moving a category, its whole subtree must stay within 3 levels, and it cannot be moved into itself or one of its descendants.
- Names must be unique under the same parent.
- A category that still has subcategories, articles, or files cannot be deleted.
- Categories only organize content and filter search results. Category names are not embedded, so moving or renaming a category does not trigger reprocessing.

## 4. Articles

On the **Articles** page, select a knowledge base to write, edit, and delete articles:

- The body is always Markdown, up to 1 MiB, and the title is up to 512 bytes. The editor does not render a preview: the body is parsed as Markdown and headings shape the chunks. After the article is processed, select **View chunks** in the article list to check the actual chunks.
- Headings are used for chunking: each chunk carries its heading path, which is shown in search results.
- After saving, an article becomes **Pending** and the processing worker chunks and embeds it, after which it becomes **Searchable**. Changing only the title, category, or sort order does not trigger reprocessing.
- After the body changes, only the changed sections are embedded again; unchanged chunks reuse their existing vectors.
- Failed articles show the failure reason and can be retried. **View chunks** lets you check whether chunking works as expected.
- Deleting an article also deletes its chunks and cannot be undone.

## 5. Files

On the **Files** page, you can upload, preview, download, and delete files. **File content is read-only**: only the title, category, and sort order can be changed. To replace the content, delete the file and upload it again.

Upload rules:

- `.md`, `.markdown`, `.txt`, and `.pdf` are supported. You can select or drop multiple files at once and choose a target category.
- By default each file is limited to 10 MiB and each upload to 20 files, controlled by `KNOWLEDGE_UPLOAD_MAX_BYTES` and `KNOWLEDGE_UPLOAD_MAX_FILES`.
- Markdown and plain text are decoded as UTF-8, falling back to GBK; files that fail both are rejected. The text is stored directly and the original file is not kept. A Markdown title comes from the front matter `title`, then the first level-1 heading, then the file name; plain text uses the file name.
- A PDF must start with `%PDF-`. The original is saved under `KNOWLEDGE_FILE_DIR`, text is extracted in the background, and the title defaults to the file name.
- When the knowledge base already has a file with identical content, the result reports a duplicate and the file is not saved. After confirming, choose **Upload duplicates anyway**; duplicate PDFs share one original file.
- Each file gets its own result: uploaded, duplicate, or rejected with a reason.

PDF processing:

- Text is extracted from the text layer by the built-in pdfium engine; no system libraries are needed. The engine loads on the first parse, which takes a few seconds.
- Each chunk records its start and end pages, shown in search results as a page range.
- **Scanned PDFs without a text layer are not supported yet.** A PDF with fewer than 20 visible characters per page on average is treated as scanned and fails immediately with the reason "未识别到文字，暂不支持扫描件" (no text found; scanned files are not supported). Encrypted, corrupted, or oversized PDFs (more than 500 pages by default) also fail immediately, and retrying does not help. Parse timeouts and missing originals are retried automatically with backoff.

Preview and download:

- **Preview** shows the extracted text page by page. A PDF has nothing to preview until it is parsed.
- **Download** returns the original upload for PDFs, and the stored UTF-8 text for Markdown and plain text, which may not match the original file byte for byte.
- Deleting a file removes its record and chunks; the original file is also deleted when no other file still uses it.

## 6. Processing states

Articles and files have four processing states:

| State | Meaning |
| --- | --- |
| Pending | Stored and waiting for the processing worker. |
| Processing | Being parsed, chunked, or embedded. |
| Searchable | Processed and available to search. |
| Failed | Still failing after retries, or hit a non-retryable error such as a scanned PDF. The list shows the reason, and the item can be retried manually. |

Every Backend instance runs the processing worker, which polls every 5 seconds by default. Embedding failures are retried after 1, 5, 15, and 60 minutes, and an item is marked failed after 5 attempts. If the provider rejects a chunk, for example because it exceeds the model's input limit, the item fails immediately; reduce the maximum chunk length or edit the content, then retry. If a provider is down for a long time, check it on the **Providers** page first, then retry the failed items after it recovers.

## 7. Change vector settings (reprocessing)

On the **Knowledge bases** page, click **Vector settings** to change the embedding model, dimensions, or chunking parameters:

1. Click **Estimate impact** to see how many chunks will be deleted, how many articles and files will be reprocessed, and the estimated token usage based on the current chunks.
2. After **Confirm and reprocess**, **all existing chunks and vectors are deleted immediately**, and every article and file is queued again. PDFs are not parsed again; their extracted text is reused.
3. While reprocessing, the knowledge base is in the **Reprocessing** state. Search keeps working, but only processed content can be found and results are incomplete. The state returns to **Ready** when all content is processed.

Notes:

- Old vectors are not kept. If the new model does not work well, switch back to the original model and reprocess again.
- Reprocessing a large knowledge base takes time and incurs embedding costs; do it during off-peak hours.
- If the new model's provider fails during reprocessing, most content will be temporarily unsearchable. Watch the progress and failure counts in the list, and switch back to the original model if needed.
- Nothing is reprocessed when the settings do not change.

## 8. Search test

On the **Search test** page, select a knowledge base, optionally filter by a category (including all its subcategories), enter a question of up to 2000 bytes, and choose how many results to return (5 by default, up to 20).

Search runs two paths at the same time:

- **Vector search** embeds the question and finds the most similar chunks.
- **Keyword search** extracts up to 5 keywords from the question (common stop words are removed, and longer Chinese segments are split into adjacent two-character terms) and ranks chunks by the number of matched keywords and their similarity.

Vector candidates whose cosine distance exceeds the knowledge base's relevance threshold are filtered out first; keyword matches are not affected. The two result lists are merged with Reciprocal Rank Fusion (RRF). If a rerank model is configured, four times the requested number of fused candidates (at least 20, at most 50) are sent to its provider, with at most 2,000 characters of each chunk, and then ordered by relevance score; the requested number of results is returned afterward. Reranking has a 10-second timeout. If it fails or returns an invalid response, search returns the original RRF order and shows a fallback notice. Each result shows the source type (article or file), category path, title, heading path or page range, chunk text, fused score, rerank score when available, and its rank in each path. The top of the page shows the search mode and the time spent in each stage.

The search mode falls back automatically in the following cases, and the page shows a notice:

| Mode | When |
| --- | --- |
| Hybrid | Normal case. |
| Keyword only | Embedding the question failed, for example because of a provider failure or timeout. |
| Vector only | No usable keywords could be extracted from the question. |

When neither path is available, `KNOWLEDGE_SEARCH_UNAVAILABLE` is returned; try again later. A disabled knowledge base cannot be searched.

## 9. Search by members and applications

### 9.1 Access

Search access is configured on **user groups**, the same way as model access: when you create or edit a group on the **User groups** page, select under **Knowledge bases** the knowledge bases its members and applications may search. Changes take effect when you save.

- Access is denied by default: a knowledge base that no group grants can only be searched by administrators on the **Search test** page.
- Members and applications get access through their groups, and access is the union of all their groups. Disabled groups grant nothing.
- A disabled knowledge base cannot be newly granted; existing grants can be kept or revoked. Nobody can search a disabled knowledge base, and its grants apply again once it is re-enabled.
- Deleting a group or a knowledge base deletes its grants. Grants and revocations are recorded in the operation log.
- The **Knowledge base** page shows which groups each knowledge base is granted to, read-only, in the **Authorized groups** column and in the edit dialog; disabled groups are marked as disabled. A new knowledge base has no grants, and the page reminds you to grant it to a group after it is created.

### 9.2 Search API

These endpoints authenticate with a member's or application's Access Key (either `Authorization: Bearer <Key>` or `X-Api-Key`, not both) and return `{code, message, data}`:

| Endpoint | Description |
| --- | --- |
| `GET /api/v1/me/knowledge-bases` | Lists the knowledge bases the caller can search (ID, name, description, status), newest ID first, up to 500. |
| `GET /api/v1/me/knowledge-bases/{id}/categories` | Returns a flat list of categories (ID, parent ID, depth, name); assemble the tree by `parentId`. |
| `POST /api/v1/me/knowledge-bases/{id}/search` | Searches with the body `{"query": "question", "categoryId": "optional category ID", "topK": 5}`. |

Search works the same way as the **Search test** (see section 8). Each result includes the source type and ID, title, file name, category path, heading path, page range, chunk text, and score, without debugging details such as ranks, distances, or timings. A knowledge base that the caller cannot access, does not exist, or is disabled always returns 404, so its existence is not revealed.

### 9.3 Usage and quota

When a member or application searches, the tokens used to embed the question and to rerank are recorded under the **caller** and count toward the monthly usage of the groups that grant the knowledge base. Before searching, Zentrola checks the caller's personal monthly quota and the monthly quotas of those groups; if any of them is used up, the request fails with 429 `BUDGET_EXCEEDED`. The caller does not need access to the embedding or rerank model.

## 10. Usage and cost

Embedding and rerank usage from background processing and from the administrators' **Search test** is recorded under the built-in system principal "知识库" (knowledge base), together with the knowledge base it belongs to. It appears as **System (knowledge base)** on the **Usage analytics** and **Cost management** pages, separate from users and applications. Usage from searches by members and applications is recorded under the caller (see 9.3). Embedding models are billed on input tokens only: configure an input price for the model in the provider credential's model prices; the output price can be 0. Rerank cost requires a model price and token usage reported by the provider.

## 11. Troubleshooting

**A member's search returns 404.** Make sure one of the enabled groups of the member (or application) grants the knowledge base, and the knowledge base is not disabled.

**A member's search returns 429 `BUDGET_EXCEEDED`.** The monthly token quota of the member, or of a group that grants the knowledge base, is used up. Add quota or wait for the next calendar month.

**No embedding model can be selected when creating a knowledge base.** Make sure the model type is **Embedding**, the model is enabled, and it is mapped on exactly one provider.

**No rerank model can be selected.** Make sure its model type is **Rerank**, it is enabled, and an active provider has an OpenAI-compatible endpoint, an enabled API key credential, and the model mapping. Check that its upstream supports the `/rerank` request and response format described above.

**Search shows a rerank fallback notice.** The provider failed, timed out, or returned an invalid response. Search still returns the RRF results; check the provider configuration and logs.

**Disabling, deleting, or editing an embedding model reports `EMBEDDING_MODEL_IN_USE`.** A knowledge base uses the model. Switch those knowledge bases to another model in **Vector settings**, or delete them, and then try again.

**A file stays Pending.** Make sure the Backend is running, and check the Backend logs for errors starting with `KNOWLEDGE_PROCESS_`. A disabled knowledge base does not process new content.

**A PDF fails with "未识别到文字" (no text found).** It is a scanned PDF, and this version has no OCR. Use a PDF with a text layer, or convert the content to Markdown and upload that instead.

**Downloading a PDF reports a missing original (`KNOWLEDGE_ORIGINAL_FILE_MISSING`).** In multi-instance deployments, `KNOWLEDGE_FILE_DIR` must be shared by all Backend instances. When restoring from backup, the original-file directory and the database must come from the same point in time. See [Knowledge base file storage](operations.md#knowledge-base-file-storage).

**Uploading large files returns 413 or times out.** Behind Nginx, raise `client_max_body_size` and the timeouts for the upload path; see [`nginx-multi-instance.conf`](nginx-multi-instance.conf).
