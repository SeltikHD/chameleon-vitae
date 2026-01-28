// Package groq provides an AI adapter using the Groq API with Llama models.
package groq

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/SeltikHD/chameleon-vitae/internal/core/domain"
	"github.com/SeltikHD/chameleon-vitae/internal/core/ports"
)

const (
	baseURL          = "https://api.groq.com/openai/v1"
	defaultMaxTokens = 4096
)

// Config holds Groq API configuration.
type Config struct {
	// APIKey is the Groq API key.
	APIKey string

	// ModelGeneration is the model used for content generation (summary, tailoring).
	ModelGeneration string

	// ModelAnalysis is the model used for analysis tasks (job analysis, scoring).
	ModelAnalysis string

	// MaxRetries is the maximum number of retries on rate limit errors.
	MaxRetries int

	// Timeout is the HTTP request timeout.
	Timeout time.Duration
}

// DefaultConfig returns a Config with sensible defaults.
func DefaultConfig() Config {
	return Config{
		ModelGeneration: "llama-3.3-70b-versatile",
		ModelAnalysis:   "meta-llama/llama-4-scout-17b-16e-instruct",
		MaxRetries:      3,
		Timeout:         60 * time.Second,
	}
}

// Client implements ports.AIProvider using the Groq API.
type Client struct {
	config     Config
	httpClient *http.Client
}

// New creates a new Groq API client.
func New(cfg Config) (*Client, error) {
	if cfg.APIKey == "" {
		return nil, fmt.Errorf("groq: API key is required")
	}

	if cfg.ModelGeneration == "" {
		cfg.ModelGeneration = DefaultConfig().ModelGeneration
	}
	if cfg.ModelAnalysis == "" {
		cfg.ModelAnalysis = DefaultConfig().ModelAnalysis
	}
	if cfg.MaxRetries == 0 {
		cfg.MaxRetries = DefaultConfig().MaxRetries
	}
	if cfg.Timeout == 0 {
		cfg.Timeout = DefaultConfig().Timeout
	}

	return &Client{
		config: cfg,
		httpClient: &http.Client{
			Timeout: cfg.Timeout,
		},
	}, nil
}

// AnalyzeJob analyzes a job description and extracts key requirements.
func (c *Client) AnalyzeJob(ctx context.Context, req ports.AnalyzeJobRequest) (*ports.JobAnalysis, error) {
	prompt := fmt.Sprintf(`Analyze the following job description and extract key information.

Job Description:
%s

Provide a JSON response with the following structure:
{
  "title": "extracted job title",
  "company": "company name if found",
  "required_skills": ["list", "of", "required", "skills"],
  "preferred_skills": ["list", "of", "nice-to-have", "skills"],
  "keywords": ["important", "keywords", "from", "description"],
  "seniority_level": "junior/mid/senior/lead/executive",
  "years_experience": null or number,
  "summary": "brief 2-3 sentence summary of the role"
}

IMPORTANT: Respond ONLY with valid JSON. Do not include markdown formatting or additional text.`, req.JobDescription)

	response, err := c.chatCompletion(ctx, c.config.ModelAnalysis, prompt, 0.3)
	if err != nil {
		return nil, fmt.Errorf("groq: analyze job failed: %w", err)
	}

	var result struct {
		Title           string   `json:"title"`
		Company         string   `json:"company"`
		RequiredSkills  []string `json:"required_skills"`
		PreferredSkills []string `json:"preferred_skills"`
		Keywords        []string `json:"keywords"`
		SeniorityLevel  string   `json:"seniority_level"`
		YearsExperience *int     `json:"years_experience"`
		Summary         string   `json:"summary"`
	}

	// Uses cleanJSON to ensure we get the valid block
	if err := json.Unmarshal([]byte(cleanJSON(response)), &result); err != nil {
		log.Printf("json to parse: %s", cleanJSON(response))
		return nil, fmt.Errorf("groq: failed to parse job analysis: %w", err)
	}

	return &ports.JobAnalysis{
		Title:           result.Title,
		Company:         result.Company,
		RequiredSkills:  result.RequiredSkills,
		PreferredSkills: result.PreferredSkills,
		Keywords:        result.Keywords,
		SeniorityLevel:  result.SeniorityLevel,
		YearsExperience: result.YearsExperience,
		Summary:         result.Summary,
	}, nil
}

// SelectExperienceBullets selects bullets from Work/Freelance experiences.
// Rules: Max 3 experiences, Match Rate > 50%, each experience must have 1-3 bullets.
func (c *Client) SelectExperienceBullets(ctx context.Context, req ports.SelectExperienceBulletsRequest) (*ports.ExperienceBulletSelection, error) {
	// Build bullet list with experience context.
	var bulletsText strings.Builder
	for i, bullet := range req.AvailableBullets {
		meta, hasMeta := req.ExperienceMetadata[bullet.ExperienceID]
		expLabel := bullet.ExperienceID
		if hasMeta {
			expLabel = fmt.Sprintf("%s at %s", meta.Title, meta.Organization)
		}
		fmt.Fprintf(&bulletsText, "%d. [BULLET_ID: %s] [EXP_ID: %s] [EXP: %s] %s\n",
			i+1, bullet.ID, bullet.ExperienceID, expLabel, bullet.Content)
	}

	// Determine max experiences.
	maxExp := req.MaxExperiences
	if maxExp <= 0 {
		maxExp = 1
	}

	// Determine min experiences.
	minExp := req.MinExperiences
	if minExp <= 0 {
		minExp = 1
	}

	// Calculate bullet limits based on target pages.
	maxBullets := 8
	if req.TargetPages >= 2 {
		maxBullets = 15
	}

	prompt := fmt.Sprintf(`You are an expert resume consultant. Select the most relevant WORK EXPERIENCE bullets.

=== JOB REQUIREMENTS ===
Title: %s
Company: %s
Required Skills: %s
Preferred Skills: %s
Keywords: %s
Summary: %s

=== STRICT SELECTION RULES ===

1. Select between %d to %d work experiences. If the total available experiences are fewer than the minimum, select ALL available experiences.
2. Every selected experience MUST have at least 1 bullet, ideally 2-3.
3. THRESHOLD: Only include bullets with relevance > 50%% to the job. If an experience has no bullets above 50%%, select the most relevant bullet.
4. Maximum %d bullets total for a %d-page resume.
5. Prioritize: Direct skill matches > Quantifiable achievements > Most recent > Relevant industry > Leadership.

=== AVAILABLE EXPERIENCE BULLETS ===
%s

=== OUTPUT FORMAT ===
Return ONLY a JSON object. No markdown, no explanation outside JSON.

{
  "selected_experience_ids": ["exp_id_1", "exp_id_2"],
  "selected_bullet_ids": ["bullet_id_1", "bullet_id_2", ...],
  "reasoning": "Brief explanation of selection strategy"
}`,
		req.JobAnalysis.Title,
		req.JobAnalysis.Company,
		strings.Join(req.JobAnalysis.RequiredSkills, ", "),
		strings.Join(req.JobAnalysis.PreferredSkills, ", "),
		strings.Join(req.JobAnalysis.Keywords, ", "),
		req.JobAnalysis.Summary,
		minExp,
		maxExp,
		maxBullets, req.TargetPages,
		bulletsText.String(),
	)

	log.Printf("SelectExperienceBullets prompt: %s", prompt)

	response, err := c.chatCompletion(ctx, c.config.ModelAnalysis, prompt, 0.3)
	if err != nil {
		return nil, fmt.Errorf("groq: select experience bullets failed: %w", err)
	}

	var result struct {
		SelectedExperienceIDs []string `json:"selected_experience_ids"`
		SelectedBulletIDs     []string `json:"selected_bullet_ids"`
		Reasoning             string   `json:"reasoning"`
	}

	if err := json.Unmarshal([]byte(cleanJSON(response)), &result); err != nil {
		log.Printf("json to parse: %s", cleanJSON(response))
		return nil, fmt.Errorf("groq: failed to parse experience bullet selection: %w", err)
	}

	return &ports.ExperienceBulletSelection{
		SelectedExperienceIDs: result.SelectedExperienceIDs,
		SelectedBulletIDs:     result.SelectedBulletIDs,
		Reasoning:             result.Reasoning,
	}, nil
}

// SelectProjectBullets selects bullets from Projects with strict thresholds.
// Rules: Match Rate > 70%, projects are optional "fillers".
func (c *Client) SelectProjectBullets(ctx context.Context, req ports.SelectProjectBulletsRequest) (*ports.ProjectBulletSelection, error) {
	// If no space available, return empty selection.
	if !req.SpaceAvailable {
		return &ports.ProjectBulletSelection{
			SelectedProjectIDs:       []string{},
			SelectedBulletsByProject: make(map[string][]string),
			Reasoning:                "No space available for projects",
		}, nil
	}

	// Build project list with bullets.
	var projectsText strings.Builder
	for i, project := range req.AvailableProjects {
		fmt.Fprintf(&projectsText, "\n### Project %d: %s [PROJECT_ID: %s]\n", i+1, project.Name, project.ID)
		if project.Description != nil {
			fmt.Fprintf(&projectsText, "Description: %s\n", *project.Description)
		}
		fmt.Fprintf(&projectsText, "Tech Stack: %s\n", strings.Join(project.TechStack, ", "))
		fmt.Fprintf(&projectsText, "Bullets:\n")
		for j, bullet := range project.Bullets {
			fmt.Fprintf(&projectsText, "  %d. [BULLET_ID: %s] %s\n", j+1, bullet.ID, bullet.Content)
		}
	}

	prompt := fmt.Sprintf(`You are an expert resume consultant. Select the most relevant PROJECT bullets.

=== JOB REQUIREMENTS ===
Title: %s
Company: %s
Required Skills: %s
Keywords: %s

=== STRICT SELECTION RULES (CRITICAL) ===

1. Projects are "SECOND CLASS CITIZENS" - optional fillers.
2. QUANTITY: Select EXACTLY %d projects. If the available projects are fewer than this target, select ALL available projects.
3. THRESHOLD: Ideally, include bullets with match rate > 70%%.
4. FALLBACK: If a selected project has NO bullets meeting the 70%% threshold, you MUST select the SINGLE highest-scoring bullet. Never leave a selected project empty.
5. Maximum 2-3 bullets per project. Prioritize: Direct skill matches > Quantifiable achievements > Recent projects > Relevant industry.

=== AVAILABLE PROJECTS ===
%s

=== OUTPUT FORMAT ===
Return ONLY a JSON object. No markdown, no explanation outside JSON.

{
  "selected_project_ids": ["proj_id_1"],
  "selected_bullets_by_project": {
    "proj_id_1": ["bullet_id_1", "bullet_id_2"]
  },
  "reasoning": "Brief explanation of selection strategy"
}`,
		req.JobAnalysis.Title,
		req.JobAnalysis.Company,
		strings.Join(req.JobAnalysis.RequiredSkills, ", "),
		strings.Join(req.JobAnalysis.Keywords, ", "),
		req.TargetNumber,
		projectsText.String(),
	)

	response, err := c.chatCompletion(ctx, c.config.ModelAnalysis, prompt, 0.3)
	if err != nil {
		return nil, fmt.Errorf("groq: select project bullets failed: %w", err)
	}

	var result struct {
		SelectedProjectIDs       []string            `json:"selected_project_ids"`
		SelectedBulletsByProject map[string][]string `json:"selected_bullets_by_project"`
		Reasoning                string              `json:"reasoning"`
	}

	if err := json.Unmarshal([]byte(cleanJSON(response)), &result); err != nil {
		log.Printf("json to parse: %s", cleanJSON(response))
		return nil, fmt.Errorf("groq: failed to parse project bullet selection: %w", err)
	}

	if result.SelectedBulletsByProject == nil {
		result.SelectedBulletsByProject = make(map[string][]string)
	}

	return &ports.ProjectBulletSelection{
		SelectedProjectIDs:       result.SelectedProjectIDs,
		SelectedBulletsByProject: result.SelectedBulletsByProject,
		Reasoning:                result.Reasoning,
	}, nil
}

// TailorBullet rewrites a bullet to better match job requirements.
func (c *Client) TailorBullet(ctx context.Context, req ports.TailorBulletRequest) (*ports.TailoredBulletResult, error) {
	prompt := fmt.Sprintf(`You are an expert Resume Writer and STAR Method Specialist. Your task is to optimize a specific experience bullet point.

ORIGINAL BULLET:
%s

TARGET CONTEXT:
- Job Title: %s
- Required Skills: %s
- Keywords: %s

TASK INSTRUCTIONS:
1. **Analyze & Polish:** First, check the original bullet for grammar and clarity. Fix any errors.
2. **STAR Method Check:** Does the bullet follow the STAR method (Situation, Task, **Action**, **Result**)?
   - *If YES (it has a clear action and quantifiable result):* Keep the structure close to the original. Do not rewrite unnecessary parts.
   - *If NO (it is vague, e.g., "Worked on API"):* Rewrite it to include a specific **Action** and a measurable **Result** (e.g., "Architected a REST API handling **10k requests/sec**").
3. **Keyword Integration:** Naturally weave in the provided keywords if they fit the context.
4. **Style:** Write strictly in %s.

SMART BOLDING (CRITICAL):
Apply **bold** markdown syntax to specific high-value terms. Use bolding for:
- **Hard Skills/Tech Stack:** (e.g., **Go**, **PostgreSQL**, **Docker**)
- **Quantifiable Metrics:** (e.g., **30%% reduction**, **500ms**, **$1M revenue**)
- **Strong Action Verbs:** (e.g., **Orchestrated**, **Deployed**, **Optimized**)
*Constraint:* Limit to 3-5 bolded terms per bullet to ensure readability.

IMPORTANT: Return ONLY the final JSON. No markdown blocks, no intro text.

Response format (JSON ONLY):
{
  "tailored_content": "The optimized bullet string with **markdown** formatting",
  "keywords": ["list", "of", "keywords", "used"]
}`,
		req.Bullet.Content,
		req.JobAnalysis.Title,
		strings.Join(req.JobAnalysis.RequiredSkills, ", "),
		strings.Join(req.JobAnalysis.Keywords, ", "),
		req.Style,
	)

	response, err := c.chatCompletion(ctx, c.config.ModelGeneration, prompt, 0.7)
	if err != nil {
		return nil, fmt.Errorf("groq: tailor bullet failed: %w", err)
	}

	var result struct {
		TailoredContent string   `json:"tailored_content"`
		Keywords        []string `json:"keywords"`
	}

	if err := json.Unmarshal([]byte(cleanJSON(response)), &result); err != nil {
		log.Printf("json to parse: %s", cleanJSON(response))
		return nil, fmt.Errorf("groq: failed to parse tailored bullet: %w", err)
	}

	return &ports.TailoredBulletResult{
		OriginalID:      req.Bullet.ID,
		TailoredContent: result.TailoredContent,
		Keywords:        result.Keywords,
	}, nil
}

// GenerateSummary generates a professional summary tailored to the job.
func (c *Client) GenerateSummary(ctx context.Context, req ports.GenerateSummaryRequest) (*ports.SummaryResult, error) {
	userName := "Professional"
	if req.User.Name != nil {
		userName = *req.User.Name
	}

	var bulletsContext strings.Builder
	for _, bullet := range req.SelectedBullets {
		fmt.Fprintf(&bulletsContext, "- %s\n", bullet.Content)
	}

	prompt := fmt.Sprintf(`Generate a professional summary for a resume application.

CANDIDATE INFO:
- Name: %s
- Headline: %s
- Current Summary: %s

KEY ACHIEVEMENTS (selected for this job):
%s

TARGET JOB:
- Title: %s
- Company: %s
- Required Skills: %s
- Summary: %s

Write a compelling 3-4 sentence professional summary that:
1. Highlights relevant experience and skills
2. Incorporates key achievements
3. Aligns with the target job requirements
4. Uses confident, professional language
5. Is written in %s

SMART BOLDING (REQUIRED):
Apply **bold** markdown syntax to highlight:
- Years of experience (e.g., **7+ years**)
- Key technical domains (e.g., **distributed systems**, **machine learning**)
- Core competencies (e.g., **architecting**, **scaling**, **leading teams**)
- Notable achievements or metrics (e.g., **Fortune 500**, **$10M revenue**)
Use sparingly - maximum 4-6 bold terms in the summary to maintain readability.

IMPORTANT: Respond ONLY with valid JSON.

Respond with JSON:
{
  "summary": "the generated professional summary with **bold** highlights"
}`,
		userName,
		stringPtr(req.User.Headline),
		stringPtr(req.User.Summary),
		bulletsContext.String(),
		req.JobAnalysis.Title,
		req.JobAnalysis.Company,
		strings.Join(req.JobAnalysis.RequiredSkills, ", "),
		req.JobAnalysis.Summary,
		req.TargetLanguage,
	)

	response, err := c.chatCompletion(ctx, c.config.ModelGeneration, prompt, 0.8)
	if err != nil {
		return nil, fmt.Errorf("groq: generate summary failed: %w", err)
	}

	var result struct {
		Summary string `json:"summary"`
	}

	if err := json.Unmarshal([]byte(cleanJSON(response)), &result); err != nil {
		log.Printf("json to parse: %s", cleanJSON(response))
		return nil, fmt.Errorf("groq: failed to parse summary: %w", err)
	}

	return &ports.SummaryResult{
		Summary: result.Summary,
	}, nil
}

// ScoreMatch calculates a match score between resume and job.
func (c *Client) ScoreMatch(ctx context.Context, req ports.ScoreMatchRequest) (*domain.MatchScore, error) {
	var skillsList strings.Builder
	for _, skill := range req.UserSkills {
		fmt.Fprintf(&skillsList, "- %s (proficiency: %d%%)\n", skill.Name, skill.ProficiencyLevel.Int())
	}

	var experiencesText strings.Builder
	if req.Resume != nil {
		fmt.Fprintf(&experiencesText, "Summary: %s\n\n", req.Resume.Summary)
		for _, exp := range req.Resume.Experiences {
			fmt.Fprintf(&experiencesText, "%s at %s:\n", exp.Title, exp.Organization)
			for _, bullet := range exp.Bullets {
				fmt.Fprintf(&experiencesText, "  - %s\n", bullet.TailoredContent)
			}
		}
	}

	prompt := fmt.Sprintf(`Score how well this resume matches the job requirements.

JOB REQUIREMENTS:
- Title: %s
- Required Skills: %s
- Preferred Skills: %s
- Years Experience: %v
- Summary: %s

CANDIDATE SKILLS:
%s

RESUME CONTENT:
%s

Analyze the match and provide a score from 0-100 based on:
1. Skill alignment (40%%)
2. Experience relevance (30%%)
3. Seniority fit (15%%)
4. Keyword coverage (15%%)

IMPORTANT: Respond ONLY with valid JSON.

Respond with JSON:
{
  "score": 85,
  "breakdown": {
    "skills": 90,
    "experience": 80,
    "seniority": 85,
    "keywords": 75
  },
  "explanation": "Brief explanation of the score"
}`,
		req.JobAnalysis.Title,
		strings.Join(req.JobAnalysis.RequiredSkills, ", "),
		strings.Join(req.JobAnalysis.PreferredSkills, ", "),
		req.JobAnalysis.YearsExperience,
		req.JobAnalysis.Summary,
		skillsList.String(),
		experiencesText.String(),
	)

	response, err := c.chatCompletion(ctx, c.config.ModelAnalysis, prompt, 0.2)
	if err != nil {
		return nil, fmt.Errorf("groq: score match failed: %w", err)
	}

	var result struct {
		Score int `json:"score"`
	}

	if err := json.Unmarshal([]byte(cleanJSON(response)), &result); err != nil {
		log.Printf("json to parse: %s", cleanJSON(response))
		return nil, fmt.Errorf("groq: failed to parse match score: %w", err)
	}

	score, err := domain.NewMatchScore(result.Score)
	if err != nil {
		return nil, fmt.Errorf("groq: invalid score value: %w", err)
	}

	return &score, nil
}

// TailorProjectBullet rewrites a project bullet to better match job requirements.
func (c *Client) TailorProjectBullet(ctx context.Context, req ports.TailorProjectBulletRequest) (*ports.TailoredBulletResult, error) {
	projectContext := req.Project.Name
	if req.Project.Description != nil {
		projectContext += ": " + *req.Project.Description
	}

	prompt := fmt.Sprintf(`You are an expert Resume Writer. Optimize this PROJECT bullet point.

ORIGINAL BULLET:
%s

PROJECT CONTEXT:
- Project: %s
- Tech Stack: %s

TARGET JOB:
- Title: %s
- Required Skills: %s
- Keywords: %s

TASK INSTRUCTIONS:
1. Polish the bullet for grammar and clarity.
2. Emphasize technical skills that match the job requirements.
3. Include measurable outcomes if possible.
4. Write in %s.

SMART BOLDING:
Apply **bold** to:
- Technologies from tech stack that match job requirements
- Quantifiable metrics (e.g., **50%% faster**, **10k users**)
- Strong action verbs
*Constraint:* Maximum 3-4 bolded terms.

IMPORTANT: Return ONLY JSON. No markdown blocks.

{
  "tailored_content": "The optimized bullet with **markdown** formatting",
  "keywords": ["matched", "keywords"]
}`,
		req.Bullet.Content,
		projectContext,
		strings.Join(req.Project.TechStack, ", "),
		req.JobAnalysis.Title,
		strings.Join(req.JobAnalysis.RequiredSkills, ", "),
		strings.Join(req.JobAnalysis.Keywords, ", "),
		req.TargetLanguage,
	)

	response, err := c.chatCompletion(ctx, c.config.ModelGeneration, prompt, 0.7)
	if err != nil {
		return nil, fmt.Errorf("groq: tailor project bullet failed: %w", err)
	}

	var result struct {
		TailoredContent string   `json:"tailored_content"`
		Keywords        []string `json:"keywords"`
	}

	if err := json.Unmarshal([]byte(cleanJSON(response)), &result); err != nil {
		log.Printf("json to parse: %s", cleanJSON(response))
		return nil, fmt.Errorf("groq: failed to parse tailored project bullet: %w", err)
	}

	return &ports.TailoredBulletResult{
		OriginalID:      req.Bullet.ID,
		TailoredContent: result.TailoredContent,
		Keywords:        result.Keywords,
	}, nil
}

// CondenseContent selects which bullets to KEEP to fit within target page count.
// CRITICAL: This does NOT rewrite content - only decides what to remove.
// The AI acts as a "Ruthless Layout Editor".
func (c *Client) CondenseContent(ctx context.Context, req ports.CondenseContentRequest) (*ports.CondenseContentResult, error) {
	// Build experiences text with bullet IDs.
	var experiencesText strings.Builder
	var allExpBulletIDs []string
	for _, exp := range req.Content.Experiences {
		fmt.Fprintf(&experiencesText, "\n### %s at %s [EXP_ID: %s]\n", exp.Title, exp.Organization, exp.ExperienceID)
		for _, bullet := range exp.Bullets {
			fmt.Fprintf(&experiencesText, "- [BULLET_ID: %s] %s\n", bullet.BulletID, bullet.TailoredContent)
			allExpBulletIDs = append(allExpBulletIDs, bullet.BulletID)
		}
	}

	// Build projects text with bullet IDs (if any).
	var projectsText strings.Builder
	var allProjBulletIDs []string
	hasProjects := len(req.Content.Projects) > 0
	if hasProjects {
		for _, proj := range req.Content.Projects {
			fmt.Fprintf(&projectsText, "\n### %s [PROJECT_ID: %s]\n", proj.Name, proj.ProjectID)
			for _, bullet := range proj.Bullets {
				fmt.Fprintf(&projectsText, "- [BULLET_ID: %s] %s\n", bullet.BulletID, bullet.TailoredContent)
				allProjBulletIDs = append(allProjBulletIDs, bullet.BulletID)
			}
		}
	}

	// Determine phase-specific instructions.
	var phaseInstructions string
	switch req.Phase {
	case 1:
		phaseInstructions = `PHASE 1: Remove Project Bullets First
- Projects are OPTIONAL "filler" content.
- Remove the least relevant project bullets first.
- Keep at most 1-2 bullets per project.
- If a project has no bullets left, mark it for removal.`
	case 2:
		phaseInstructions = `PHASE 2: Remove Entire Projects Section
- The resume is still over the page limit after Phase 1.
- REMOVE ALL PROJECT BULLETS. Projects must go entirely.
- Return empty lists for project_bullet_ids_to_keep.
- Set remove_projects to true.`
	case 3:
		phaseInstructions = `PHASE 3: Trim Experience Bullets (Last Resort)
- Projects are already removed.
- Now we must trim work experience bullets.
- Remove bullets from the OLDEST/least relevant experiences first.
- EVERY experience must keep at least 1 bullet.
- Prioritize keeping quantifiable achievements and skill matches.`
	default:
		phaseInstructions = `Remove the least relevant bullets starting with projects.`
	}

	prompt := fmt.Sprintf(`You are a RUTHLESS Layout Editor. The resume is %d pages but MUST fit in %d page(s).
Reduction needed: approximately %d%%.

%s

=== CURRENT EXPERIENCES ===
%s

=== CURRENT PROJECTS ===
%s

=== CRITICAL RULES ===
1. DO NOT REWRITE ANY TEXT. Preserve original content exactly.
2. Return lists of bullet IDs to KEEP, not to remove.
3. Every experience MUST have at least 1 bullet.
4. Be aggressive - it's better to have a clean 1-page resume than a cramped 2-page.

=== OUTPUT FORMAT ===
Return ONLY a JSON object. No markdown, no explanation outside JSON.

{
  "experience_bullet_ids_to_keep": ["bullet_id_1", "bullet_id_2"],
  "project_bullet_ids_to_keep": ["proj_bullet_1"],
  "remove_projects": false
}`,
		req.CurrentPages,
		req.TargetPages,
		req.ReductionPercentage,
		phaseInstructions,
		experiencesText.String(),
		projectsText.String(),
	)

	response, err := c.chatCompletion(ctx, c.config.ModelAnalysis, prompt, 0.2)
	if err != nil {
		return nil, fmt.Errorf("groq: condense content failed: %w", err)
	}

	var result struct {
		ExpBulletIDsToKeep  []string `json:"experience_bullet_ids_to_keep"`
		ProjBulletIDsToKeep []string `json:"project_bullet_ids_to_keep"`
		RemoveProjects      bool     `json:"remove_projects"`
	}

	if err := json.Unmarshal([]byte(cleanJSON(response)), &result); err != nil {
		log.Printf("json to parse: %s", cleanJSON(response))
		return nil, fmt.Errorf("groq: failed to parse condensed content: %w", err)
	}

	// If Phase 2, force remove all projects.
	if req.Phase == 2 {
		result.RemoveProjects = true
		result.ProjBulletIDsToKeep = []string{}
	}

	return &ports.CondenseContentResult{
		KeepBulletIDs:        result.ExpBulletIDsToKeep,
		KeepProjectBulletIDs: result.ProjBulletIDsToKeep,
		RemoveProjects:       result.RemoveProjects,
	}, nil
}

// Close releases any resources held by the AI provider.
func (c *Client) Close() error {
	c.httpClient.CloseIdleConnections()
	return nil
}

// chatCompletion sends a chat completion request to Groq API.
func (c *Client) chatCompletion(ctx context.Context, model, prompt string, temperature float64) (string, error) {
	reqBody := map[string]any{
		"model": model,
		"messages": []map[string]string{
			{"role": "user", "content": prompt},
		},
		"max_tokens":  defaultMaxTokens,
		"temperature": temperature,
	}

	body, err := json.Marshal(reqBody)
	if err != nil {
		return "", fmt.Errorf("failed to marshal request: %w", err)
	}

	var lastErr error
	for attempt := 0; attempt <= c.config.MaxRetries; attempt++ {
		if attempt > 0 {
			// Exponential backoff.
			backoff := time.Duration(1<<uint(attempt-1)) * time.Second
			select {
			case <-ctx.Done():
				return "", ctx.Err()
			case <-time.After(backoff):
			}
		}

		req, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/chat/completions", bytes.NewReader(body))
		if err != nil {
			return "", fmt.Errorf("failed to create request: %w", err)
		}

		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+c.config.APIKey)

		resp, err := c.httpClient.Do(req)
		if err != nil {
			lastErr = err
			continue
		}
		defer resp.Body.Close()

		respBody, err := io.ReadAll(resp.Body)
		if err != nil {
			lastErr = fmt.Errorf("failed to read response: %w", err)
			continue
		}

		if resp.StatusCode == http.StatusTooManyRequests {
			lastErr = fmt.Errorf("rate limited (attempt %d/%d)", attempt+1, c.config.MaxRetries+1)
			continue
		}

		if resp.StatusCode != http.StatusOK {
			return "", fmt.Errorf("API error (status %d): %s", resp.StatusCode, string(respBody))
		}

		var response struct {
			Choices []struct {
				Message struct {
					Content string `json:"content"`
				} `json:"message"`
			} `json:"choices"`
		}

		// Warning: This unmarshal handles the GROQ API response (which is always standard JSON),
		// so using cleanJSON here is usually not necessary for the API envelope itself, but harmless.
		if err := json.Unmarshal(respBody, &response); err != nil {
			return "", fmt.Errorf("failed to parse response: %w", err)
		}

		if len(response.Choices) == 0 {
			return "", fmt.Errorf("no choices in response")
		}

		content := response.Choices[0].Message.Content

		// Removed manual trim logic here.
		// We rely on the caller using cleanJSON() which is more robust.
		return content, nil
	}

	return "", fmt.Errorf("max retries exceeded: %w", lastErr)
}

// stringPtr safely dereferences a string pointer.
func stringPtr(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// cleanJSON extracts the *last* valid JSON content from a string.
// This handles cases where the LLM "thinks" before answering or uses markdown blocks.
func cleanJSON(input string) string {
	input = strings.TrimSpace(input)

	// Regex to find markdown code blocks: ```json ... ``` or just ``` ... ```
	// (?s) allows . to match newlines
	re := regexp.MustCompile(`(?s)\x60\x60\x60(?:json)?(.*?)\x60\x60\x60`)
	matches := re.FindAllStringSubmatch(input, -1)

	// Scenario 1: LLM used markdown blocks
	if len(matches) > 0 {
		// Always take the LAST match, as it represents the final answer
		// (ignoring drafts or chain-of-thought in previous blocks)
		lastMatch := matches[len(matches)-1]
		return strings.TrimSpace(lastMatch[1])
	}

	// Scenario 2: LLM returned raw JSON without markdown
	// We assume the standard structure: find the outer braces.
	start := strings.Index(input, "{")
	end := strings.LastIndex(input, "}")

	if start != -1 && end != -1 && start < end {
		return input[start : end+1]
	}

	return input
}
