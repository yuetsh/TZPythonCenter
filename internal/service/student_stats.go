package service

import (
	"sort"
	"strings"
)

// SchoolStudentStat 是某校学生名册与已上报人数的对比。
type SchoolStudentStat struct {
	School     string `json:"school"`
	Students   int    `json:"students"`
	Reported   int    `json:"reported"`
	Unreported int    `json:"unreported"`
}

// StudentReportStatus 是单个学生在名单库中与上报记录的对比结果。
type StudentReportStatus struct {
	School         string `json:"school"`
	ClassName      string `json:"class_name"`
	Name           string `json:"name"`
	ExamNo         string `json:"exam_no"`
	Reported       bool   `json:"reported"`
	LastReportedAt string `json:"last_reported_at"`
}

type rosterStudent struct {
	School    string
	ClassName string
	Name      string
	ExamNo    string
}

// loadRosterStudents 解析全部学生名单文件并返回结构化学生记录（学校缺失时用名单归属学校补齐）。
func (s *Service) loadRosterStudents() ([]rosterStudent, error) {
	rows, err := s.db.Query(`SELECT school, filename, content FROM rosters WHERE kind<>?`, RosterKindTeacher)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]rosterStudent, 0)
	for rows.Next() {
		var rosterSchool, filename string
		var content []byte
		if err := rows.Scan(&rosterSchool, &filename, &content); err != nil {
			return nil, err
		}
		entries, perr := parseRosterEntries(filename, content)
		if perr != nil {
			s.logf("名单解析失败，已跳过 [%s] %s: %v", rosterSchool, filename, perr)
			continue
		}
		for _, e := range entries {
			sch := strings.TrimSpace(e.School)
			if sch == "" {
				sch = strings.TrimSpace(rosterSchool)
			}
			out = append(out, rosterStudent{
				School:    sch,
				ClassName: strings.TrimSpace(e.ClassName),
				Name:      strings.TrimSpace(e.Name),
				ExamNo:    strings.TrimSpace(e.ExamNo),
			})
		}
	}
	return out, rows.Err()
}

// loadSubmittedExamNos 返回已上报记录的索引：school -> exam_no -> 最近上报时间。
func (s *Service) loadSubmittedExamNos() (map[string]map[string]string, error) {
	rows, err := s.db.Query(`SELECT school, exam_no, MAX(last_received_at) FROM submissions
		WHERE exam_no <> '' GROUP BY school, exam_no`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := map[string]map[string]string{}
	for rows.Next() {
		var school, examNo, lastAt string
		if err := rows.Scan(&school, &examNo, &lastAt); err != nil {
			return nil, err
		}
		school = strings.TrimSpace(school)
		examNo = strings.TrimSpace(examNo)
		if out[school] == nil {
			out[school] = map[string]string{}
		}
		if lastAt > out[school][examNo] {
			out[school][examNo] = lastAt
		}
	}
	return out, rows.Err()
}

// studentReportStats 按学校对比名单学生数与已上报人数（按准考证号匹配）：
// 已上报 = 该校学生名单中已出现在上报记录里的准考证号数量（多场次只计一次）。
func (s *Service) studentReportStats() ([]SchoolStudentStat, int, error) {
	students, err := s.loadRosterStudents()
	if err != nil {
		return nil, 0, err
	}
	submitted, err := s.loadSubmittedExamNos()
	if err != nil {
		return nil, 0, err
	}

	// 名单学生：school -> exam_no 集合；无准考证号的学生无法匹配上报，单独计数。
	rosterExamNos := map[string]map[string]struct{}{}
	noExam := map[string]int{}
	for _, st := range students {
		if rosterExamNos[st.School] == nil {
			rosterExamNos[st.School] = map[string]struct{}{}
		}
		if st.ExamNo == "" {
			noExam[st.School]++
			continue
		}
		rosterExamNos[st.School][st.ExamNo] = struct{}{}
	}

	// 汇总学校范围：已登记学校 + 名单中出现的学校。
	schoolSet := map[string]struct{}{}
	srows, err := s.db.Query(`SELECT name FROM schools`)
	if err != nil {
		return nil, 0, err
	}
	for srows.Next() {
		var name string
		if err := srows.Scan(&name); err != nil {
			srows.Close()
			return nil, 0, err
		}
		schoolSet[strings.TrimSpace(name)] = struct{}{}
	}
	if err := srows.Err(); err != nil {
		srows.Close()
		return nil, 0, err
	}
	srows.Close()
	for sch := range rosterExamNos {
		schoolSet[sch] = struct{}{}
	}

	out := make([]SchoolStudentStat, 0, len(schoolSet))
	totalReported := 0
	for sch := range schoolSet {
		count := len(rosterExamNos[sch]) + noExam[sch]
		reported := 0
		for examNo := range rosterExamNos[sch] {
			if _, ok := submitted[sch][examNo]; ok {
				reported++
			}
		}
		totalReported += reported
		out = append(out, SchoolStudentStat{
			School:     sch,
			Students:   count,
			Reported:   reported,
			Unreported: count - reported,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].School < out[j].School })
	return out, totalReported, nil
}

// ListStudentReportStatus 返回名单库中每名学生的上报状态，用于概览精确到班级和个人的对比。
func (s *Service) ListStudentReportStatus() ([]StudentReportStatus, error) {
	students, err := s.loadRosterStudents()
	if err != nil {
		return nil, err
	}
	submitted, err := s.loadSubmittedExamNos()
	if err != nil {
		return nil, err
	}
	out := make([]StudentReportStatus, 0, len(students))
	for _, st := range students {
		lastAt := ""
		reported := false
		if st.ExamNo != "" {
			if t, ok := submitted[st.School][st.ExamNo]; ok {
				reported = true
				lastAt = t
			}
		}
		out = append(out, StudentReportStatus{
			School:         st.School,
			ClassName:      st.ClassName,
			Name:           st.Name,
			ExamNo:         st.ExamNo,
			Reported:       reported,
			LastReportedAt: lastAt,
		})
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.School != b.School {
			return a.School < b.School
		}
		if a.ClassName != b.ClassName {
			return naturalLess(a.ClassName, b.ClassName)
		}
		if a.ExamNo != b.ExamNo {
			return naturalLess(a.ExamNo, b.ExamNo)
		}
		return a.Name < b.Name
	})
	return out, nil
}
