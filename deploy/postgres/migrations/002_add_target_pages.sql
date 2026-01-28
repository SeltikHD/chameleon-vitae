-- ============================================================================
-- Migration: Add target_pages column to resumes table
-- ============================================================================
-- Date: 2026-01-27
-- Description: Adds support for user-specified target page count for resumes.
--              Users can specify 1-10 pages, and the system will enforce
--              this limit through content selection and PDF optimization.
-- ============================================================================

-- Add target_pages column with default of 1 page
ALTER TABLE resumes
ADD COLUMN IF NOT EXISTS target_pages INTEGER DEFAULT 1;

-- Add constraint to ensure valid page counts (1-10 pages)
ALTER TABLE resumes
ADD CONSTRAINT chk_target_pages
CHECK (target_pages >= 1 AND target_pages <= 10);

-- Add comment for documentation
COMMENT ON COLUMN resumes.target_pages IS
'Target number of pages for the resume PDF (1-10). System will enforce this via content selection and optimization.';

-- ============================================================================
-- Rollback (if needed):
-- ALTER TABLE resumes DROP CONSTRAINT IF EXISTS chk_target_pages;
-- ALTER TABLE resumes DROP COLUMN IF EXISTS target_pages;
-- ============================================================================
