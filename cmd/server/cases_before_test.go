package main

import (
	"net/http"

	"github.com/kaifafafa8-jpg/niuniu-pan/internal/post"
)

// Chapters 1 to 4: until a post is online for the first time.
var casesBeforeOnline = map[string]func(s *scene){
	"1.1": func(s *scene) {
		id := s.kolFolder(s.k, "f")
		s.expect(id, "draft nothing draft=text", "-", "no card no folder")
		s.trySend(s.k, id, http.StatusConflict)
		s.addVideo(s.k, id, "v", post.VideoFailed)
		s.expect(id, "draft red nothing draft=text v:failed", "-", "no card no folder")
		s.trySend(s.k, id, http.StatusConflict)
	},
	"3.3": func(s *scene) {
		id := s.kolFolder(s.k, "f")
		a := s.addVideo(s.k, id, "a", post.VideoFresh)
		s.addVideo(s.k, id, "b", post.VideoFresh)
		s.addVideo(s.k, id, "c", post.VideoFresh)
		s.send(s.k, id)
		s.expect(id, "waiting waiting draft=text a:fresh b:fresh c:fresh", "new text a:fresh b:fresh c:fresh", "no card no folder")
		s.wait()
		s.judge(id, 2, map[string]string{a: "模糊"})
		s.save(s.saver, id)
		s.expect(id, "published red nothing live=text a:refused(模糊) b:passed c:passed", "-", "card=text folder=b,c dot")
		s.is("today", s.today(), "0 0 1 0")
		s.is("records", s.records(), "judge=2")
		s.kolDo(s.k, "PATCH", "/videos/"+a, map[string]any{"title": "x"}, http.StatusConflict)
		s.wait()
		s.judgeVideo(a, nil, http.StatusNoContent)
		s.expect(id, "published nothing live=text a:passed b:passed c:passed", "-", "card=text folder=a,b,c update dot")
	},
}
