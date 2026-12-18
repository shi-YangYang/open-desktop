package session

import (
	"encoding/binary"
	"sync"
	"time"

	"spark-sharkode/Peer"
)

// An authenticated WebSocket stays up throughout ICE discovery. A viewer sees
// relay pictures immediately; an unavailable UDP path never blocks startup.
func (c *connection) negotiate() {
	wait := func() string {
		select {
		case <-c.ctx.Done():
			return ""
		case e := <-c.signals:
			return e.Body
		case <-time.After(8 * time.Second):
			return ""
		}
	}
	var p *peer.Link
	var err error
	if c.owner.host {
		offer := wait()
		if offer == "" {
			return
		}
		p, err = peer.NewAnswerLink(c.owner.stun(), offer)
		if err != nil {
			return
		}
		defer p.Close()
		answer, err := p.Answer(offer)
		if err != nil || c.send("answer", answer, nil) != nil {
			return
		}
	} else {
		p, err = peer.NewLink(c.owner.stun(), "")
		if err != nil {
			return
		}
		defer p.Close()
		if p.OpenInput() != nil || p.EnableVideoReceiver() != nil {
			return
		}
		offer, err := p.Offer()
		if err != nil || c.send("offer", offer, nil) != nil {
			return
		}
		answer := wait()
		if answer == "" || p.Accept(answer) != nil {
			return
		}
	}
	stop := func() { p.Close() }
	done := make(chan struct{})
	go func() {
		select {
		case <-c.ctx.Done():
			stop()
		case <-done:
		}
	}()
	defer close(done)
	if !p.Ready(6000) || c.ctx.Err() != nil {
		return
	}
	c.direct.Store(p)
	defer c.useRelay()
	var wg sync.WaitGroup
	defer func() { stop(); wg.Wait() }()
	wg.Go(func() {
		defer stop()
		for c.ctx.Err() == nil {
			packet, err := p.ReadInput(500)
			if err != nil {
				return
			}
			if len(packet) == 1 {
				continue
			}
			e, err := unpack(packet)
			if err != nil || e.Kind != "action" && e.Kind != "receipt" && e.Kind != "seen" && e.Kind != "probe" && e.Kind != "echo" || c.handle(e, true) != nil {
				return
			}
		}
	})
	if !c.owner.host {
		wg.Go(func() {
			defer stop()
			for c.ctx.Err() == nil {
				b, err := p.ReadVideo(500)
				if err != nil {
					return
				}
				if len(b) == 1 {
					continue
				}
				if len(b) < 5 {
					return
				}
				n := int(binary.BigEndian.Uint32(b))
				if n <= 0 || n > 16384 || n >= len(b)-4 {
					return
				}
				if c.receiveFrame(&Event{Body: string(b[4 : 4+n]), Data: b[4+n:]}, true) != nil {
					return
				}
			}
		})
	}
	// Still pictures use reliable ordered SCTP instead of the video RTP track.
	for c.ctx.Err() == nil {
		b, err := p.Read(1000)
		if err != nil {
			if err.Error() == "peer timed out" && p.Ready(0) {
				continue
			}
			return
		}
		e, err := unpack(b)
		if err != nil || e.Kind != "frame" || c.handle(e, true) != nil {
			return
		}
	}
}

func (c *connection) useRelay() {
	if p := c.direct.Swap(nil); p != nil {
		c.flow.reset()
		p.Close()
	}
}

func (c *connection) publish(body string, data []byte) error {
	f, err := parsePicture(body, data)
	if err != nil {
		return err
	}
	p := c.direct.Load()
	size := len(body) + len(data)
	if p != nil {
		if !c.flow.reserve(f.ID, size, f.key(), true, time.Now()) {
			return nil
		}
		if f.Codec == "jpeg" {
			err = p.Send(pack("frame", body, data))
		} else {
			// The original media track embeds the authenticated frame identity as SEI.
			// Keep the SPS/PPS in-band for RTP decoders as well as in frame metadata.
			avcc := data
			if len(f.Sets) > 0 {
				avcc = make([]byte, 0, len(data)+len(f.Sets[0])+len(f.Sets[1])+8)
				for _, set := range f.Sets {
					avcc = binary.BigEndian.AppendUint32(avcc, uint32(len(set)))
					avcc = append(avcc, set...)
				}
				avcc = append(avcc, data...)
			}
			err = p.WriteVideo([]byte(body), avcc, int64(f.Stamp*90000))
		}
		if err == nil {
			return nil
		}
		c.useRelay()
	}
	if f.Codec == "avc" {
		if !c.flow.reserveAVC(c.ctx, f.ID, size, f.key()) {
			return nil
		}
	} else if !c.flow.reserve(f.ID, size, true, false, time.Now()) {
		return nil
	}
	if err = c.send("frame", body, data); err != nil {
		c.stop()
	}
	return err
}
