package main

import (
	"strings"
	"sync"
)

type ntfyMessage struct {
	ID      string `json:"id"`
	Event   string `json:"event"`
	Topic   string `json:"topic"`
	Title   string `json:"title"`
	Message string `json:"message"`
}

// State is keyed by server|topic so the same topic name on two hosts stays
// separate.
func stateKey(server, topic string) string { return server + "|" + topic }

func splitKey(key string) (server, topic string) {
	parts := strings.SplitN(key, "|", 2)
	if len(parts) == 2 {
		return parts[0], parts[1]
	}
	return "", key
}

func firstKey(c Config) string {
	for _, h := range c.Hosts {
		if len(h.Topics) > 0 {
			return stateKey(h.Server, h.Topics[0])
		}
	}
	return ""
}

func shortHost(server string) string {
	s := strings.TrimPrefix(strings.TrimPrefix(server, "https://"), "http://")
	if i := strings.IndexByte(s, '/'); i >= 0 {
		s = s[:i]
	}
	return s
}

// TopicState is the latest seen data for one subscription.
type TopicState struct {
	Count int
	Title string
	Body  string
	Time  string
}

var topicStates = struct {
	sync.Mutex
	data map[string]TopicState
}{data: make(map[string]TopicState)}

func stateOf(key string) TopicState {
	topicStates.Lock()
	defer topicStates.Unlock()
	return topicStates.data[key]
}

func recordMessage(key, title, body, at string) int {
	topicStates.Lock()
	defer topicStates.Unlock()
	s := topicStates.data[key]
	s.Count++
	s.Title, s.Body, s.Time = title, body, at
	topicStates.data[key] = s
	return s.Count
}

func resetStates(c Config) {
	topicStates.Lock()
	defer topicStates.Unlock()
	topicStates.data = make(map[string]TopicState)
	for _, h := range c.Hosts {
		for _, t := range h.Topics {
			topicStates.data[stateKey(h.Server, t)] = TopicState{}
		}
	}
}
