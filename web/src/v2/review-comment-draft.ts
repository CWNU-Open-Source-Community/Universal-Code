import { matchesPendingDraft, type DraftSubmission, type V2ManagedDraft } from "./draft-context";

export type ReviewCommentResult = "added" | "unsaved" | "blocked";

/** Append to the current document, preserving attachments and other windows' versions. */
export function appendReviewComment(draft: V2ManagedDraft, comment: string, submissions: readonly DraftSubmission[] = []): ReviewCommentResult {
  if (draft.state.error) return "blocked";
  const current = draft.document.read(draft.scope);
  if (current.conflict || current.error) return "blocked";
  const pending = submissions.some((submission) =>
    matchesPendingDraft(submission, draft.scope.workspaceID, current.snapshot.text, { scope: draft.scope, state: current }));
  const text = pending ? "" : current.snapshot.text;
  const result = draft.document.update(draft.scope, { text: text ? `${text}\n\n${comment}` : comment }, current.ref);
  // A failed local-storage write still retains the complete snapshot in memory.
  return result.persisted && !result.error && !result.conflict ? "added" : "unsaved";
}
