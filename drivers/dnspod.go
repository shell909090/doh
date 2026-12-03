package drivers

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"io/ioutil"
	"net"
	"net/http"
	"strconv"
	"strings"

	"github.com/miekg/dns"
)

type DnsPodClient struct {
	URL       string
	transport *http.Transport
}

func NewDnsPodClient(URL string, body json.RawMessage) (cli *DnsPodClient) {
	cli = &DnsPodClient{}
	if body != nil {
		err := json.Unmarshal(body, &cli)
		if err != nil {
			panic(err.Error())
		}
	}

	cli.URL = URL
	cli.transport = &http.Transport{
		Proxy: http.ProxyFromEnvironment,
	}
	return
}

func (cli *DnsPodClient) Url() (u string) {
	return cli.URL
}

func (cli *DnsPodClient) Exchange(ctx context.Context, quiz *dns.Msg) (ans *dns.Msg, err error) {
	if quiz.Question[0].Qtype != dns.TypeA {
		return nil, ErrBadQtype
	}

	req, err := http.NewRequestWithContext(ctx, "GET", cli.URL, nil)
	if err != nil {
		logger.Error(err.Error())
		return
	}

	query := req.URL.Query()
	query.Add("dn", quiz.Question[0].Name)
	query.Add("ttl", "1")

	opt := quiz.IsEdns0()
	if e := clientSubnet(quiz); e != nil {
		query.Add("ip", e.Address.String())
	}

	req.URL.RawQuery = query.Encode()

	resp, err := cli.transport.RoundTrip(req)
	if err != nil {
		logger.Error(err.Error())
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		err = ErrRequest
		return
	}

	bresp, err := ioutil.ReadAll(resp.Body)
	if err != nil {
		logger.Error(err.Error())
		return
	}
	sresp := string(bresp)

	ans = &dns.Msg{
		MsgHdr: dns.MsgHdr{
			Id:       quiz.Id,
			Response: true,
			Opcode:   dns.OpcodeQuery,
			Rcode:    dns.RcodeSuccess,
		},
		Compress: quiz.Compress,
		Question: quiz.Question,
	}

	if err = appendDnsPodRecords(ans, quiz, sresp); err != nil {
		return
	}

	if opt != nil {
		ans.Extra = append(ans.Extra, opt)
	}

	return
}

type DnsPodHandler struct {
	EdnsClientSubnet string
	cli              Client
}

func NewDnsPodHandler(cli Client, EdnsClientSubnet string) (handler *DnsPodHandler) {
	handler = &DnsPodHandler{
		EdnsClientSubnet: EdnsClientSubnet,
		cli:              cli,
	}
	return
}

func (handler *DnsPodHandler) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	defer req.Body.Close()

	err := req.ParseForm()
	if err != nil {
		logger.Error(err.Error())
		w.WriteHeader(http.StatusBadRequest)
		return
	}

	quiz := &dns.Msg{}
	name := req.Form.Get("dn")
	quiz.SetQuestion(dns.Fqdn(name), dns.TypeA)
	quiz.SetEdns0(4096, true)

	ecs := req.Form.Get("ip")
	err = HttpSetEdns0Subnet(w, req, ecs, handler.EdnsClientSubnet, quiz)
	if err != nil {
		return
	}

	logger.Infof("dnspod server query: %s", quiz.Question[0].Name)

	ctx := context.Background()
	ans, err := handler.cli.Exchange(ctx, quiz)
	if err != nil {
		logger.Error(err.Error())
		w.WriteHeader(http.StatusBadGateway)
		return
	}

	isttl := req.Form.Get("ttl")
	var secs []string
	for _, rr := range ans.Answer {
		switch v := rr.(type) {
		case *dns.A:
			if isttl == "" {
				secs = append(secs, v.A.String())
			} else {
				secs = append(secs, fmt.Sprintf("%s,%d", v.A.String(), v.Hdr.Ttl))
			}
		}
	}

	w.WriteHeader(http.StatusOK)
	io.WriteString(w, strings.Join(secs, ";"))
	return
}

func appendDnsPodRecords(ans, quiz *dns.Msg, sresp string) (err error) {
	var records []dns.RR
	for _, rec := range strings.Split(sresp, ";") {
		var ttl uint64
		if strings.Contains(rec, ",") {
			r := strings.SplitN(rec, ",", 2)
			ttl, err = strconv.ParseUint(r[1], 10, 32)
			if err != nil {
				logger.Error(err.Error())
				return
			}
			rec = r[0]
		}
		rr := &dns.A{
			Hdr: dns.RR_Header{
				Name:   quiz.Question[0].Name,
				Rrtype: dns.TypeA,
				Class:  quiz.Question[0].Qclass,
				Ttl:    uint32(ttl),
			},
			A: net.ParseIP(rec),
		}
		records = append(records, rr)
	}

	ans.Answer = append(ans.Answer, records...)
	return
}
