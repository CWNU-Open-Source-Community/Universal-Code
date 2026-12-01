package domain

import "testing"

func TestThreadQuestionReplyUsesOriginalRequestAndFieldIDs(t *testing.T) {
	group := ThreadQuestionRequest{RequestID: "request-a", Questions: []ThreadQuestion{
		{ID: "main", Question: "文件名？"}, {ID: "archive", Question: "文件名？"},
	}}
	reply := ThreadQuestionReply{RequestID: group.RequestID, Answers: map[string]string{
		"archive": "备份", "main": "年度报告",
	}}
	text, err := group.ReplyContent(reply)
	if err != nil || text != "文件名？\n年度报告\n\n文件名？\n备份" {
		t.Fatalf("reply for two matching question labels: %q, %v", text, err)
	}
	reply.RequestID = "request-b"
	if _, err := group.ReplyContent(reply); err == nil {
		t.Fatal("accepted answers to a different request")
	}
	reply.RequestID = group.RequestID
	delete(reply.Answers, "archive")
	reply.Answers["copy"] = "备份"
	if _, err := group.ReplyContent(reply); err == nil {
		t.Fatal("accepted a substituted field ID")
	}
}
