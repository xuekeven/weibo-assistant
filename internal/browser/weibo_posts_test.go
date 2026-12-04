package browser

import "testing"

func TestParseWeiboUserPostsOriginalAndRepost(t *testing.T) {
	body := []byte(`{"ok":1,"data":{"list":[
		{"id":123,"mblogid":"AbC","created_at":"Fri Dec 04 10:00:00 +0800 2026","text_raw":"原创正文","user":{"id":1401527553,"screen_name":"tombkeeper"}},
		{"id":124,"mblogid":"AbD","created_at":"Fri Dec 04 10:01:00 +0800 2026","text":"转发评论","user":{"id":1401527553,"screen_name":"tombkeeper"},"retweeted_status":{"id":90,"text_raw":"被转发原文","user":{"id":42,"screen_name":"原作者"}}}
	]}}`)
	posts, err := ParseWeiboUserPosts(body, "1401527553")
	if err != nil {
		t.Fatal(err)
	}
	if len(posts) != 2 || posts[0].IsRepost || posts[0].Content != "原创正文" ||
		!posts[1].IsRepost || posts[1].RepostedContent != "被转发原文" || posts[1].RepostedAuthorName != "原作者" {
		t.Fatalf("unexpected parsed posts: %#v", posts)
	}
}
