// Package services contains the application services (use cases).
package services

import (
	"context"
	"fmt"

	"github.com/SeltikHD/chameleon-vitae/internal/core/domain"
	"github.com/SeltikHD/chameleon-vitae/internal/core/ports"
)

// ResumeService handles resume generation and management use cases.
type ResumeService struct {
	resumeRepo     ports.ResumeRepository
	userRepo       ports.UserRepository
	experienceRepo ports.ExperienceRepository
	bulletRepo     ports.BulletRepository
	skillRepo      ports.SkillRepository
	languageRepo   ports.SpokenLanguageRepository
	educationRepo  ports.EducationRepository
	projectRepo    ports.ProjectRepository
	aiProvider     ports.AIProvider
	pdfEngine      ports.PDFEngine
	jobParser      ports.JobParser
	fileStorage    ports.FileStorage
}

// NewResumeService creates a new ResumeService with required dependencies.
func NewResumeService(
	resumeRepo ports.ResumeRepository,
	userRepo ports.UserRepository,
	experienceRepo ports.ExperienceRepository,
	bulletRepo ports.BulletRepository,
	skillRepo ports.SkillRepository,
	languageRepo ports.SpokenLanguageRepository,
	educationRepo ports.EducationRepository,
	projectRepo ports.ProjectRepository,
	aiProvider ports.AIProvider,
	pdfEngine ports.PDFEngine,
	jobParser ports.JobParser,
	fileStorage ports.FileStorage,
) *ResumeService {
	return &ResumeService{
		resumeRepo:     resumeRepo,
		userRepo:       userRepo,
		experienceRepo: experienceRepo,
		bulletRepo:     bulletRepo,
		skillRepo:      skillRepo,
		languageRepo:   languageRepo,
		educationRepo:  educationRepo,
		projectRepo:    projectRepo,
		aiProvider:     aiProvider,
		pdfEngine:      pdfEngine,
		jobParser:      jobParser,
		fileStorage:    fileStorage,
	}
}

// ParseJobURLRequest contains parameters for parsing a job URL.
type ParseJobURLRequest struct {
	URL string
}

// ParseJobURL parses a job description from a URL using Jina Reader.
func (s *ResumeService) ParseJobURL(ctx context.Context, req ParseJobURLRequest) (*ports.ParsedJob, error) {
	parsedJob, err := s.jobParser.ParseJobURL(ctx, req.URL)
	if err != nil {
		return nil, fmt.Errorf("failed to parse job URL: %w", err)
	}
	return parsedJob, nil
}

// CreateResumeRequest contains parameters for creating a resume.
type CreateResumeRequest struct {
	UserID         string
	JobDescription string
	JobTitle       *string
	CompanyName    *string
	JobURL         *string
	TargetLanguage string
	TargetPages    int
}

// CreateResume creates a new resume draft.
func (s *ResumeService) CreateResume(ctx context.Context, req CreateResumeRequest) (*domain.Resume, error) {
	// Verify user exists.
	_, err := s.userRepo.GetByID(ctx, req.UserID)
	if err != nil {
		return nil, fmt.Errorf("user not found: %w", err)
	}

	// Create resume.
	resume, err := domain.NewResume(req.UserID, req.JobDescription)
	if err != nil {
		return nil, err
	}

	if req.TargetLanguage != "" {
		resume.TargetLanguage = req.TargetLanguage
	}

	// Set target pages (default to 1 if not specified or invalid).
	targetPages := req.TargetPages
	if targetPages < 1 || targetPages > 10 {
		targetPages = 1
	}
	if err := resume.SetTargetPages(targetPages); err != nil {
		return nil, err
	}

	if req.JobTitle != nil || req.CompanyName != nil || req.JobURL != nil {
		title := ""
		company := ""
		url := ""
		if req.JobTitle != nil {
			title = *req.JobTitle
		}
		if req.CompanyName != nil {
			company = *req.CompanyName
		}
		if req.JobURL != nil {
			url = *req.JobURL
		}
		resume.SetJobDetails(title, company, url)
	}

	if err := resume.Validate(); err != nil {
		return nil, err
	}

	if err := s.resumeRepo.Create(ctx, resume); err != nil {
		return nil, fmt.Errorf("failed to create resume: %w", err)
	}

	return resume, nil
}

// GetResume retrieves a resume by ID.
func (s *ResumeService) GetResume(ctx context.Context, resumeID string) (*domain.Resume, error) {
	resume, err := s.resumeRepo.GetByID(ctx, resumeID)
	if err != nil {
		return nil, fmt.Errorf("failed to get resume: %w", err)
	}
	return resume, nil
}

// ListResumesRequest contains parameters for listing resumes.
type ListResumesRequest struct {
	UserID string
	Status *string
	Limit  int
	Offset int
}

// ListResumesResponse contains the result of listing resumes.
type ListResumesResponse struct {
	Resumes []domain.Resume
	Total   int
}

// ListResumes lists resumes for a user with optional status filter.
func (s *ResumeService) ListResumes(ctx context.Context, req ListResumesRequest) (*ListResumesResponse, error) {
	opts := ports.ListOptions{
		Limit:  req.Limit,
		Offset: req.Offset,
	}

	if opts.Limit == 0 {
		opts = ports.DefaultListOptions()
	}

	var resumes []domain.Resume
	var total int
	var err error

	if req.Status != nil && *req.Status != "" {
		status, parseErr := domain.ParseResumeStatus(*req.Status)
		if parseErr != nil {
			return nil, parseErr
		}
		resumes, total, err = s.resumeRepo.ListByUserIDAndStatus(ctx, req.UserID, status, opts)
	} else {
		resumes, total, err = s.resumeRepo.ListByUserID(ctx, req.UserID, opts)
	}

	if err != nil {
		return nil, fmt.Errorf("failed to list resumes: %w", err)
	}

	return &ListResumesResponse{
		Resumes: resumes,
		Total:   total,
	}, nil
}

// TailorResumeRequest contains parameters for tailoring a resume.
type TailorResumeRequest struct {
	ResumeID   string
	MaxBullets int
}

// TailorResume generates AI-tailored content for a resume.
// This uses the split selection logic: Experiences first, then Projects as fillers.
func (s *ResumeService) TailorResume(ctx context.Context, req TailorResumeRequest) (*domain.Resume, error) {
	// Get the resume.
	resume, err := s.resumeRepo.GetByID(ctx, req.ResumeID)
	if err != nil {
		return nil, fmt.Errorf("failed to get resume: %w", err)
	}

	// Get user profile.
	user, err := s.userRepo.GetByID(ctx, resume.UserID)
	if err != nil {
		return nil, fmt.Errorf("failed to get user: %w", err)
	}

	// Get all user's bullets (for work experiences only).
	allBullets, err := s.bulletRepo.ListByUserID(ctx, resume.UserID)
	if err != nil {
		return nil, fmt.Errorf("failed to get bullets: %w", err)
	}

	if len(allBullets) == 0 {
		return nil, domain.ErrNoBulletsAvailable
	}

	// Get all user's experiences.
	allExperiences, _, err := s.experienceRepo.ListByUserIDWithBullets(ctx, resume.UserID, ports.ListOptions{Limit: 100})
	if err != nil {
		return nil, fmt.Errorf("failed to get experiences: %w", err)
	}

	// Build experience metadata map.
	expMetadata := make(map[string]ports.ExperienceMeta, len(allExperiences))
	for _, exp := range allExperiences {
		expMetadata[exp.ID] = ports.ExperienceMeta{
			Title:        exp.Title,
			Organization: exp.Organization,
			StartDate:    exp.StartDate.String(),
			IsCurrent:    exp.IsCurrent,
		}
	}

	// Get all user's projects with bullets.
	allProjects, err := s.projectRepo.ListByUserIDWithBullets(ctx, resume.UserID)
	if err != nil {
		return nil, fmt.Errorf("failed to get projects: %w", err)
	}

	// Get user's skills.
	skills, err := s.skillRepo.ListByUserID(ctx, resume.UserID)
	if err != nil {
		return nil, fmt.Errorf("failed to get skills: %w", err)
	}

	// ========== STEP 1: Analyze Job Description ==========
	jobAnalysis, err := s.aiProvider.AnalyzeJob(ctx, ports.AnalyzeJobRequest{
		JobDescription: resume.JobDescription,
		TargetLanguage: resume.TargetLanguage,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to analyze job: %w", err)
	}

	// Update job details from analysis if not already set.
	if resume.JobTitle == nil && jobAnalysis.Title != "" {
		resume.SetJobDetails(jobAnalysis.Title, jobAnalysis.Company, "")
	}

	// Determine min experiences based on target pages.
	minExperiences := resume.TargetPages*2 - 1

	// Determine max experiences based on target pages.
	maxExperiences := minExperiences + int(resume.TargetPages/2)

	// ========== STEP 2: Select Experience Bullets (Priority #1) ==========
	expSelection, err := s.aiProvider.SelectExperienceBullets(ctx, ports.SelectExperienceBulletsRequest{
		JobAnalysis:        jobAnalysis,
		AvailableBullets:   allBullets,
		ExperienceMetadata: expMetadata,
		MinExperiences:     minExperiences,
		MaxExperiences:     maxExperiences,
		TargetLanguage:     resume.TargetLanguage,
		TargetPages:        resume.TargetPages,
	})

	if err != nil {
		return nil, fmt.Errorf("failed to select experience bullets: %w", err)
	}

	resume.SelectedBullets = expSelection.SelectedBulletIDs

	// ========== STEP 3: Select Project Bullets (Priority #2 - Fillers) ==========
	// Only select projects if we have space (estimate based on experience bullets).
	estimatedExpBullets := len(expSelection.SelectedBulletIDs)
	uniqueExps := make(map[string]struct{})
	for _, bid := range expSelection.SelectedBulletIDs {
		for _, b := range allBullets {
			if b.ID == bid {
				uniqueExps[b.ExperienceID] = struct{}{}
				break
			}
		}
	}

	spaceAvailable := float64(estimatedExpBullets)/float64(len(uniqueExps)*3) < 0.7

	targetNumber := 2
	if resume.TargetPages >= 2 {
		targetNumber = 3
	}

	var projSelection *ports.ProjectBulletSelection
	if spaceAvailable && len(allProjects) > 0 {
		projSelection, err = s.aiProvider.SelectProjectBullets(ctx, ports.SelectProjectBulletsRequest{
			JobAnalysis:       jobAnalysis,
			AvailableProjects: allProjects,
			TargetNumber:      targetNumber,
			TargetLanguage:    resume.TargetLanguage,
			TargetPages:       resume.TargetPages,
			SpaceAvailable:    spaceAvailable,
		})
		if err != nil {
			// Log but continue without projects.
			projSelection = &ports.ProjectBulletSelection{
				SelectedProjectIDs:       []string{},
				SelectedBulletsByProject: make(map[string][]string),
			}
		}
	} else {
		projSelection = &ports.ProjectBulletSelection{
			SelectedProjectIDs:       []string{},
			SelectedBulletsByProject: make(map[string][]string),
		}
	}

	// ========== STEP 4: Tailor Experience Bullets ==========
	selectedBullets, err := s.bulletRepo.ListByIDs(ctx, expSelection.SelectedBulletIDs)
	if err != nil {
		return nil, fmt.Errorf("failed to get selected bullets: %w", err)
	}

	tailoredBulletResults := make(map[string]ports.TailoredBulletResult)
	for _, bullet := range selectedBullets {
		tailored, err := s.aiProvider.TailorBullet(ctx, ports.TailorBulletRequest{
			Bullet:         bullet,
			JobAnalysis:    jobAnalysis,
			TargetLanguage: resume.TargetLanguage,
			Style:          "professional",
		})
		if err != nil {
			continue
		}
		tailoredBulletResults[bullet.ID] = *tailored
	}

	// ========== STEP 5: Tailor Project Bullets ==========
	tailoredProjBulletResults := make(map[string]ports.TailoredBulletResult)
	projectMap := make(map[string]domain.Project)
	for _, proj := range allProjects {
		projectMap[proj.ID] = proj
	}

	for projID, bulletIDs := range projSelection.SelectedBulletsByProject {
		proj, ok := projectMap[projID]
		if !ok {
			continue
		}
		for _, bulletID := range bulletIDs {
			// Find the bullet in the project.
			for _, bullet := range proj.Bullets {
				if bullet.ID == bulletID {
					tailored, err := s.aiProvider.TailorProjectBullet(ctx, ports.TailorProjectBulletRequest{
						Bullet:         bullet,
						Project:        &proj,
						JobAnalysis:    jobAnalysis,
						TargetLanguage: resume.TargetLanguage,
					})
					if err != nil {
						continue
					}
					tailoredProjBulletResults[bullet.ID] = *tailored
					break
				}
			}
		}
	}

	// ========== STEP 6: Generate Professional Summary ==========
	summaryResult, err := s.aiProvider.GenerateSummary(ctx, ports.GenerateSummaryRequest{
		User:            user,
		JobAnalysis:     jobAnalysis,
		SelectedBullets: selectedBullets,
		TargetLanguage:  resume.TargetLanguage,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to generate summary: %w", err)
	}

	// ========== STEP 7: Build Tailored Experiences ==========
	bulletsByExp := make(map[string][]domain.TailoredBullet)
	for _, bullet := range selectedBullets {
		if result, ok := tailoredBulletResults[bullet.ID]; ok {
			tb := domain.TailoredBullet{
				BulletID:        bullet.ID,
				OriginalContent: bullet.Content,
				TailoredContent: result.TailoredContent,
			}
			bulletsByExp[bullet.ExperienceID] = append(bulletsByExp[bullet.ExperienceID], tb)
		}
	}

	tailoredExperiences := make([]domain.TailoredExperience, 0, len(expSelection.SelectedExperienceIDs))
	for _, expID := range expSelection.SelectedExperienceIDs {
		exp, err := s.experienceRepo.GetByID(ctx, expID)
		if err != nil {
			continue
		}

		te := domain.TailoredExperience{
			ExperienceID: exp.ID,
			Title:        exp.Title,
			Organization: exp.Organization,
			StartDate:    exp.StartDate.String(),
			IsCurrent:    exp.IsCurrent,
			Bullets:      bulletsByExp[expID],
		}
		if exp.EndDate != nil {
			endStr := exp.EndDate.String()
			te.EndDate = &endStr
		}
		tailoredExperiences = append(tailoredExperiences, te)
	}

	// ========== STEP 8: Build Tailored Projects ==========
	tailoredProjects := make([]domain.TailoredProject, 0, len(projSelection.SelectedProjectIDs))
	for _, projID := range projSelection.SelectedProjectIDs {
		proj, ok := projectMap[projID]
		if !ok {
			continue
		}

		selectedBulletIDs := projSelection.SelectedBulletsByProject[projID]
		projBullets := make([]domain.TailoredBullet, 0, len(selectedBulletIDs))

		for _, bulletID := range selectedBulletIDs {
			if result, ok := tailoredProjBulletResults[bulletID]; ok {
				// Find original content.
				var originalContent string
				for _, b := range proj.Bullets {
					if b.ID == bulletID {
						originalContent = b.Content
						break
					}
				}
				projBullets = append(projBullets, domain.TailoredBullet{
					BulletID:        bulletID,
					OriginalContent: originalContent,
					TailoredContent: result.TailoredContent,
				})
			}
		}

		var startDate, endDate *string
		if proj.StartDate != nil {
			s := proj.StartDate.String()
			startDate = &s
		}
		if proj.EndDate != nil {
			e := proj.EndDate.String()
			endDate = &e
		}

		tailoredProjects = append(tailoredProjects, domain.TailoredProject{
			ProjectID:   proj.ID,
			Name:        proj.Name,
			Description: proj.Description,
			TechStack:   proj.TechStack,
			URL:         proj.URL,
			StartDate:   startDate,
			EndDate:     endDate,
			Bullets:     projBullets,
		})
	}

	// Build skill list.
	skillNames := make([]string, 0, len(skills))
	for _, skill := range skills {
		skillNames = append(skillNames, skill.Name)
	}

	// ========== STEP 9: Calculate Match Score ==========
	matchScore, err := s.aiProvider.ScoreMatch(ctx, ports.ScoreMatchRequest{
		JobAnalysis: jobAnalysis,
		Resume: &domain.ResumeContent{
			Summary:     summaryResult.Summary,
			Experiences: tailoredExperiences,
			Projects:    tailoredProjects,
			Skills:      skillNames,
		},
		UserSkills: skills,
	})
	if err != nil {
		defaultScore, _ := domain.NewMatchScore(0)
		matchScore = &defaultScore
	}

	// ========== STEP 10: Build Generated Content ==========
	generatedContent := &domain.ResumeContent{
		Summary:     summaryResult.Summary,
		Experiences: tailoredExperiences,
		Projects:    tailoredProjects,
		Skills:      skillNames,
		Analysis: &domain.ResumeAnalysis{
			MatchedKeywords: jobAnalysis.RequiredSkills,
			MissingKeywords: jobAnalysis.PreferredSkills,
			StrengthAreas:   []string{},
		},
	}

	resume.SetGeneratedContent(generatedContent)
	if err := resume.SetScore(matchScore.Int()); err != nil {
		// Ignore score setting error.
	}

	// Save the updated resume.
	if err := s.resumeRepo.Update(ctx, resume); err != nil {
		return nil, fmt.Errorf("failed to update resume: %w", err)
	}

	return resume, nil
}

// GeneratePDFRequest contains parameters for generating a PDF.
type GeneratePDFRequest struct {
	ResumeID     string
	TemplateName string
}

// GeneratePDF generates a PDF for a resume.
func (s *ResumeService) GeneratePDF(ctx context.Context, req GeneratePDFRequest) (*domain.Resume, error) {
	resume, err := s.resumeRepo.GetByID(ctx, req.ResumeID)
	if err != nil {
		return nil, fmt.Errorf("failed to get resume: %w", err)
	}

	if !resume.CanGeneratePDF() {
		return nil, domain.ErrResumeNotReady
	}

	// Get user for personal info.
	user, err := s.userRepo.GetByID(ctx, resume.UserID)
	if err != nil {
		return nil, fmt.Errorf("failed to get user: %w", err)
	}

	// Get spoken languages.
	languages, err := s.languageRepo.ListByUserID(ctx, resume.UserID)
	if err != nil {
		return nil, fmt.Errorf("failed to get languages: %w", err)
	}

	// Get education entries.
	education, err := s.educationRepo.ListByUserID(ctx, resume.UserID)
	if err != nil {
		return nil, fmt.Errorf("failed to get education: %w", err)
	}

	// Get projects with bullets.
	projects, err := s.projectRepo.ListByUserIDWithBullets(ctx, resume.UserID)
	if err != nil {
		return nil, fmt.Errorf("failed to get projects: %w", err)
	}

	// Build projects map for metadata lookup.
	projectsMap := make(map[string]domain.Project)
	for _, p := range projects {
		projectsMap[p.ID] = p
	}

	// Get user skills for categorization.
	skills, err := s.skillRepo.ListByUserID(ctx, resume.UserID)
	if err != nil {
		return nil, fmt.Errorf("failed to get skills: %w", err)
	}

	// Build HTML using Jake's Resume template.
	template := NewJakeResumeTemplate()
	html := template.Render(ResumeTemplateData{
		User:        user,
		Resume:      resume,
		Education:   education,
		ProjectsMap: projectsMap,
		Languages:   languages,
		Skills:      skills,
		FontSize:    10, // Default to 10pt
		ShowSummary: true,
		Locale:      ParseLocale(resume.TargetLanguage),
	})

	// Generate PDF.
	templateName := req.TemplateName
	if templateName == "" {
		templateName = "jake"
	}

	pdfResult, err := s.pdfEngine.GeneratePDF(ctx, ports.GeneratePDFRequest{
		HTML:         html,
		TemplateName: templateName,
		Options:      ports.DefaultPDFOptions(),
	})
	if err != nil {
		return nil, fmt.Errorf("failed to generate PDF: %w", err)
	}
	defer pdfResult.Content.Close()

	// Upload PDF to storage.
	filename := fmt.Sprintf("resumes/%s/%s.pdf", resume.UserID, resume.ID)
	uploadResult, err := s.fileStorage.Upload(ctx, ports.UploadRequest{
		Key:         filename,
		Content:     pdfResult.Content,
		ContentType: "application/pdf",
	})
	if err != nil {
		return nil, fmt.Errorf("failed to upload PDF: %w", err)
	}

	// Update resume with PDF URL.
	resume.PDFURL = &uploadResult.URL
	if err := resume.TransitionStatus(domain.ResumeStatusReviewed); err != nil {
		// Ignore status transition error.
	}

	if err := s.resumeRepo.Update(ctx, resume); err != nil {
		return nil, fmt.Errorf("failed to update resume: %w", err)
	}

	return resume, nil
}

// DownloadPDFRequest contains parameters for downloading a resume PDF.
type DownloadPDFRequest struct {
	ResumeID        string
	TemplateName    string
	ForceRegenerate bool
}

// DownloadPDFResult contains the result of downloading a PDF.
type DownloadPDFResult struct {
	Content     []byte
	Filename    string
	ContentType string
}

// DownloadPDF generates (if needed) and returns the PDF bytes for a resume.
// Implements "Ruthless Page Enforcement" - aggressively removes content to fit target pages.
func (s *ResumeService) DownloadPDF(ctx context.Context, req DownloadPDFRequest) (*DownloadPDFResult, error) {
	resume, err := s.resumeRepo.GetByID(ctx, req.ResumeID)
	if err != nil {
		return nil, fmt.Errorf("failed to get resume: %w", err)
	}

	if !resume.CanGeneratePDF() {
		return nil, domain.ErrResumeNotReady
	}

	// Get user for filename generation.
	user, err := s.userRepo.GetByID(ctx, resume.UserID)
	if err != nil {
		return nil, fmt.Errorf("failed to get user: %w", err)
	}

	// Check if PDF already exists (skip cache if force regenerate is requested).
	filename := fmt.Sprintf("resumes/%s/%s.pdf", resume.UserID, resume.ID)

	if !req.ForceRegenerate {
		// Try to download existing PDF from cache.
		reader, err := s.fileStorage.Download(ctx, filename)
		if err == nil && reader != nil {
			defer reader.Close()
			content, readErr := readAll(reader)
			if readErr == nil && len(content) > 0 {
				// Verify cached PDF meets page requirements.
				pageInfo, pageErr := AnalyzePDFPages(content, resume.TargetPages)
				if pageErr == nil && !pageInfo.ExceedsTarget {
					return &DownloadPDFResult{
						Content:     content,
						Filename:    s.generatePDFFilename(user, resume),
						ContentType: "application/pdf",
					}, nil
				}
				// If cached PDF exceeds target pages, regenerate.
			}
		}
	}

	// Get all required data for PDF generation.
	languages, err := s.languageRepo.ListByUserID(ctx, resume.UserID)
	if err != nil {
		return nil, fmt.Errorf("failed to get languages: %w", err)
	}

	education, err := s.educationRepo.ListByUserID(ctx, resume.UserID)
	if err != nil {
		return nil, fmt.Errorf("failed to get education: %w", err)
	}

	skills, err := s.skillRepo.ListByUserID(ctx, resume.UserID)
	if err != nil {
		return nil, fmt.Errorf("failed to get skills: %w", err)
	}

	templateName := req.TemplateName
	if templateName == "" {
		templateName = "jake"
	}

	// ========== RUTHLESS PAGE ENFORCEMENT LOOP ==========
	// Strategy:
	// Phase 0: Try font size reductions (10 -> 9 -> 8)
	// Phase 1: Remove project bullets (AI selects which to keep)
	// Phase 2: Remove entire projects section
	// Phase 3: Trim experience bullets (last resort)

	fontSizes := []int{10, 9, 8}
	currentContent := resume.GeneratedContent
	includeProjects := true // Start with projects included

	var pdfBytes []byte
	var currentPages int

	// Pre-fetch all projects for metadata lookup.
	allProjects, _ := s.projectRepo.ListByUserIDWithBullets(ctx, resume.UserID)
	projectsMap := make(map[string]domain.Project)
	for _, p := range allProjects {
		projectsMap[p.ID] = p
	}

	// Build a helper to generate PDF with current settings.
	generatePDF := func(fontSize int, content *domain.ResumeContent, withProjects bool) ([]byte, int, error) {
		template := NewJakeResumeTemplate()

		tempResume := *resume
		tempResume.GeneratedContent = content

		// If not rendering projects, clear them from the content copy.
		if !withProjects {
			contentCopy := *content
			contentCopy.Projects = nil
			tempResume.GeneratedContent = &contentCopy
		}

		htmlContent := template.Render(ResumeTemplateData{
			User:        user,
			Resume:      &tempResume,
			Education:   education,
			ProjectsMap: projectsMap, // Lookup map for project metadata
			Languages:   languages,
			Skills:      skills,
			FontSize:    fontSize,
			ShowSummary: true,
			Locale:      ParseLocale(resume.TargetLanguage),
		})

		pdfResult, err := s.pdfEngine.GeneratePDF(ctx, ports.GeneratePDFRequest{
			HTML:         htmlContent,
			TemplateName: templateName,
			Options:      ports.DefaultPDFOptions(),
		})
		if err != nil {
			return nil, 0, err
		}
		defer pdfResult.Content.Close()

		bytes, err := readAll(pdfResult.Content)
		if err != nil {
			return nil, 0, err
		}

		pageInfo, err := AnalyzePDFPages(bytes, resume.TargetPages)
		if err != nil {
			return bytes, 1, nil // Assume 1 page if can't count.
		}

		return bytes, pageInfo.PageCount, nil
	}

	// Phase 0: Try font size reductions.
	for _, fontSize := range fontSizes {
		pdfBytes, currentPages, err = generatePDF(fontSize, currentContent, includeProjects)
		if err != nil {
			return nil, fmt.Errorf("failed to generate PDF: %w", err)
		}

		if currentPages <= resume.TargetPages {
			break // Success!
		}
	}

	// If still over target, start the ruthless condensation phases.
	if currentPages > resume.TargetPages && currentContent != nil {
		// Phase 1: Remove project bullets.
		if len(currentContent.Projects) > 0 {
			reductionPct := max(((currentPages-resume.TargetPages)*100)/currentPages, 15)

			condensed, condenseErr := s.aiProvider.CondenseContent(ctx, ports.CondenseContentRequest{
				Content:             currentContent,
				TargetPages:         resume.TargetPages,
				CurrentPages:        currentPages,
				TargetLanguage:      resume.TargetLanguage,
				ReductionPercentage: reductionPct,
				Phase:               1, // Remove project bullets first.
			})
			if condenseErr == nil {
				// Apply the condensation - keep only specified bullets.
				currentContent = s.applyCondensation(currentContent, condensed)

				// Try generating again with smallest font.
				pdfBytes, currentPages, err = generatePDF(8, currentContent, includeProjects)
				if err == nil && currentPages <= resume.TargetPages {
					goto done
				}
			}
		}

		// Phase 2: Remove entire projects section.
		if currentPages > resume.TargetPages {
			// Simply set projects to empty.
			currentContent = &domain.ResumeContent{
				Summary:     currentContent.Summary,
				Experiences: currentContent.Experiences,
				Projects:    nil, // Remove all projects.
				Skills:      currentContent.Skills,
				Analysis:    currentContent.Analysis,
			}
			includeProjects = false

			pdfBytes, currentPages, err = generatePDF(8, currentContent, includeProjects)
			if err == nil && currentPages <= resume.TargetPages {
				goto done
			}
		}

		// Phase 3: Trim experience bullets (last resort).
		if currentPages > resume.TargetPages {
			reductionPct := max(((currentPages-resume.TargetPages)*100)/currentPages, 20)

			condensed, condenseErr := s.aiProvider.CondenseContent(ctx, ports.CondenseContentRequest{
				Content:             currentContent,
				TargetPages:         resume.TargetPages,
				CurrentPages:        currentPages,
				TargetLanguage:      resume.TargetLanguage,
				ReductionPercentage: reductionPct,
				Phase:               3, // Trim experience bullets.
			})
			if condenseErr == nil {
				currentContent = s.applyCondensation(currentContent, condensed)

				pdfBytes, currentPages, err = generatePDF(8, currentContent, includeProjects)
				// At this point, we've done all we can.
			}
		}
	}

done:
	// Upload for caching (best effort, don't fail if upload fails).
	go func() {
		uploadCtx := context.Background()
		_, uploadErr := s.fileStorage.Upload(uploadCtx, ports.UploadRequest{
			Key:         filename,
			Content:     newBytesReader(pdfBytes),
			ContentType: "application/pdf",
		})
		if uploadErr != nil {
			fmt.Printf("Warning: failed to cache PDF: %v\n", uploadErr)
		}
	}()

	return &DownloadPDFResult{
		Content:     pdfBytes,
		Filename:    s.generatePDFFilename(user, resume),
		ContentType: "application/pdf",
	}, nil
}

// applyCondensation applies the CondenseContentResult to filter bullets.
func (s *ResumeService) applyCondensation(content *domain.ResumeContent, condensed *ports.CondenseContentResult) *domain.ResumeContent {
	if condensed == nil {
		return content
	}

	// Build lookup sets for IDs to keep.
	keepBullets := make(map[string]bool)
	for _, id := range condensed.KeepBulletIDs {
		keepBullets[id] = true
	}
	keepProjBullets := make(map[string]bool)
	for _, id := range condensed.KeepProjectBulletIDs {
		keepProjBullets[id] = true
	}

	// Filter experience bullets.
	newExperiences := make([]domain.TailoredExperience, 0, len(content.Experiences))
	for _, exp := range content.Experiences {
		newBullets := make([]domain.TailoredBullet, 0)
		for _, bullet := range exp.Bullets {
			if keepBullets[bullet.BulletID] || len(condensed.KeepBulletIDs) == 0 {
				newBullets = append(newBullets, bullet)
			}
		}
		// Keep experience only if it has at least 1 bullet.
		if len(newBullets) > 0 {
			exp.Bullets = newBullets
			newExperiences = append(newExperiences, exp)
		}
	}

	// Filter project bullets (or remove entirely).
	var newProjects []domain.TailoredProject
	if !condensed.RemoveProjects && content.Projects != nil {
		for _, proj := range content.Projects {
			newBullets := make([]domain.TailoredBullet, 0)
			for _, bullet := range proj.Bullets {
				if keepProjBullets[bullet.BulletID] || len(condensed.KeepProjectBulletIDs) == 0 {
					newBullets = append(newBullets, bullet)
				}
			}
			if len(newBullets) > 0 {
				proj.Bullets = newBullets
				newProjects = append(newProjects, proj)
			}
		}
	}

	return &domain.ResumeContent{
		Summary:     content.Summary,
		Experiences: newExperiences,
		Projects:    newProjects,
		Skills:      content.Skills,
		Analysis:    content.Analysis,
	}
}

// generatePDFFilename generates a descriptive filename for the PDF.
func (s *ResumeService) generatePDFFilename(user *domain.User, resume *domain.Resume) string {
	name := user.GetDisplayName()
	if resume.CompanyName != nil && *resume.CompanyName != "" {
		return fmt.Sprintf("%s_Resume_%s.pdf", sanitizeFilename(name), sanitizeFilename(*resume.CompanyName))
	}
	if resume.JobTitle != nil && *resume.JobTitle != "" {
		return fmt.Sprintf("%s_Resume_%s.pdf", sanitizeFilename(name), sanitizeFilename(*resume.JobTitle))
	}
	return fmt.Sprintf("%s_Resume.pdf", sanitizeFilename(name))
}

// UpdateResumeRequest contains parameters for updating a resume (PUT).
type UpdateResumeRequest struct {
	ResumeID         string
	JobDescription   *string
	TargetLanguage   *string
	TargetPages      *int
	Notes            *string
	GeneratedContent *domain.ResumeContent
	Status           *string
}

// UpdateResume updates a resume with all provided fields.
func (s *ResumeService) UpdateResume(ctx context.Context, req UpdateResumeRequest) (*domain.Resume, error) {
	resume, err := s.resumeRepo.GetByID(ctx, req.ResumeID)
	if err != nil {
		return nil, fmt.Errorf("failed to get resume: %w", err)
	}

	// Update fields if provided.
	if req.JobDescription != nil {
		resume.JobDescription = *req.JobDescription
	}

	if req.TargetLanguage != nil && *req.TargetLanguage != "" {
		resume.TargetLanguage = *req.TargetLanguage
	}

	if req.TargetPages != nil && *req.TargetPages > 0 {
		if err := resume.SetTargetPages(*req.TargetPages); err != nil {
			return nil, err
		}
	}

	if req.Notes != nil {
		resume.Notes = req.Notes
	}

	if req.GeneratedContent != nil {
		resume.SetGeneratedContent(req.GeneratedContent)
	}

	if req.Status != nil && *req.Status != "" {
		newStatus, parseErr := domain.ParseResumeStatus(*req.Status)
		if parseErr != nil {
			return nil, parseErr
		}
		if err := resume.TransitionStatus(newStatus); err != nil {
			return nil, err
		}
	}

	// Invalidate cached PDF since content changed.
	if req.GeneratedContent != nil || req.TargetPages != nil || req.TargetLanguage != nil {
		// Clear the PDF URL to force regeneration.
		resume.PDFURL = nil
	}

	if err := s.resumeRepo.Update(ctx, resume); err != nil {
		return nil, fmt.Errorf("failed to update resume: %w", err)
	}

	return resume, nil
}

// UpdateResumeStatusRequest contains parameters for updating resume status.
type UpdateResumeStatusRequest struct {
	ResumeID  string
	NewStatus string
	Notes     *string
}

// UpdateResumeStatus updates the status of a resume.
func (s *ResumeService) UpdateResumeStatus(ctx context.Context, req UpdateResumeStatusRequest) (*domain.Resume, error) {
	resume, err := s.resumeRepo.GetByID(ctx, req.ResumeID)
	if err != nil {
		return nil, fmt.Errorf("failed to get resume: %w", err)
	}

	newStatus, err := domain.ParseResumeStatus(req.NewStatus)
	if err != nil {
		return nil, err
	}

	if err := resume.TransitionStatus(newStatus); err != nil {
		return nil, err
	}

	if req.Notes != nil {
		resume.Notes = req.Notes
	}

	if err := s.resumeRepo.Update(ctx, resume); err != nil {
		return nil, fmt.Errorf("failed to update resume: %w", err)
	}

	return resume, nil
}

// DeleteResume removes a resume.
func (s *ResumeService) DeleteResume(ctx context.Context, resumeID string) error {
	// Get resume to check for PDF.
	resume, err := s.resumeRepo.GetByID(ctx, resumeID)
	if err != nil {
		return fmt.Errorf("failed to get resume: %w", err)
	}

	// Delete PDF from storage if exists.
	if resume.PDFURL != nil {
		filename := fmt.Sprintf("resumes/%s/%s.pdf", resume.UserID, resume.ID)
		// Ignore delete errors for storage.
		_ = s.fileStorage.Delete(ctx, filename)
	}

	if err := s.resumeRepo.Delete(ctx, resumeID); err != nil {
		return fmt.Errorf("failed to delete resume: %w", err)
	}

	return nil
}

// Helper functions for PDF handling.

// readAll reads all bytes from a reader.
func readAll(r interface{ Read([]byte) (int, error) }) ([]byte, error) {
	var buf []byte
	chunk := make([]byte, 4096)
	for {
		n, err := r.Read(chunk)
		if n > 0 {
			buf = append(buf, chunk[:n]...)
		}
		if err != nil {
			if err.Error() == "EOF" {
				break
			}
			return buf, err
		}
	}
	return buf, nil
}

// newBytesReader creates a reader from bytes.
func newBytesReader(b []byte) *bytesReader {
	return &bytesReader{data: b}
}

type bytesReader struct {
	data   []byte
	offset int
}

func (r *bytesReader) Read(p []byte) (int, error) {
	if r.offset >= len(r.data) {
		return 0, fmt.Errorf("EOF")
	}
	n := copy(p, r.data[r.offset:])
	r.offset += n
	return n, nil
}

// sanitizeFilename removes or replaces characters that are invalid in filenames.
func sanitizeFilename(name string) string {
	var result []byte
	for i := 0; i < len(name); i++ {
		c := name[i]
		switch c {
		case '/', '\\', ':', '*', '?', '"', '<', '>', '|':
			result = append(result, '_')
		case ' ':
			result = append(result, '_')
		default:
			if c >= 32 && c < 127 {
				result = append(result, c)
			}
		}
	}
	return string(result)
}
