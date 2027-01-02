-- 编辑时归档原卷，content 同时保留原始图片。读取判分依据时必须精确匹配两项版本标识。
CREATE TABLE paper_versions (
    paper_id TEXT NOT NULL REFERENCES papers(id) ON DELETE CASCADE,
    version TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    paper_json TEXT NOT NULL,
    content BLOB NOT NULL,
    PRIMARY KEY(paper_id, version, updated_at)
);
