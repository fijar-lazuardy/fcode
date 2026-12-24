package app

import (
	"context"
	"encoding/json"
	"maps"
	"strings"
)

// questionFiles starts the keys of files that go with an answer to a question.
// They are kept as long as the rest of the answer: not over a restart.
const questionFiles = "question/"

func questionKey(requestID, questionID string) string {
	return questionFiles + requestID + "/" + questionID
}

// forgetQuestionFiles drops the files of a request that was answered or dismissed.
func (a *App) forgetQuestionFiles(requestID string) {
	maps.DeleteFunc(a.attachments, func(key string, _ []attachment) bool {
		return strings.HasPrefix(key, questionKey(requestID, ""))
	})
}

// questionAnswers is what the user answered so far, nil until every question
// has an answer. A question answered with files alone has an empty one.
func (a *App) questionAnswers(p pendingRequest, draft questionDraft) map[string]any {
	return draft.answers(p.questions, func(id string) bool { return len(a.attachments[questionKey(p.id, id)]) > 0 })
}

// answerQuestions uploads the files of the answers and sends them.
func (a *App) answerQuestions(e *Env, p pendingRequest, answers map[string]any) {
	var atts []attachment
	var of []string // question id of each file
	for _, q := range p.questions {
		for _, at := range a.attachments[questionKey(p.id, q.ID)] {
			atts, of = append(atts, at), append(of, q.ID)
		}
	}
	cmd := map[string]any{"type": "runtime-request.respond", "threadId": p.threadID, "requestId": p.id, "answers": answers}
	if len(atts) == 0 {
		a.respond(e, p.id, cmd)
		return
	}
	a.responding[p.id], a.sendErr = true, ""
	laterWithin(a, uploadTime(atts), func(ctx context.Context) (json.RawMessage, error) {
		refs, err := a.uploadAttachments(ctx, e, questionKey(p.id, ""), atts)
		if err != nil {
			return nil, err
		}
		files := map[string][]map[string]any{}
		for i, ref := range refs {
			files[of[i]] = append(files[of[i]], ref)
		}
		cmd["attachmentsByQuestionId"] = files
		return e.backend.Dispatch(ctx, cmd)
	}, func(_ json.RawMessage, err error) {
		a.responded(p.id, err)
		if err != nil {
			a.sendErr = failedUpload("Not answered: ", err)
		}
	})
}
