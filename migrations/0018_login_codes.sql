CREATE TABLE school_login_codes (
    school TEXT NOT NULL REFERENCES schools(name) ON UPDATE CASCADE ON DELETE CASCADE,
    exam_no TEXT NOT NULL,
    login_code TEXT NOT NULL,
    PRIMARY KEY(school, exam_no)
);
CREATE INDEX idx_roster_school_exam_no ON roster_entries(school, exam_no);
