package app

import "github.com/imranbru99/adala-alternative-source-code/internal/platform"

// Brand is the product description used on every page.
var Brand = platform.Brand{
	Name: "Vasculum", Tagline: "Labels that say who gave them and why",
	Description: "Vasculum is a self-hosted workspace for labelled data. Messages, reviews, documents and pictures come in and get labels by a written guideline. Rules, a classifier, a language model and people work side by side, and every label keeps its origin, its reason and the version of the guideline it was given under.",
	Repo:        "https://github.com/imranbru99/adala-alternative-source-code",
	Features: []platform.Feature{
		{Icon: "layers", Title: "Six kinds of label", Text: "One label, several labels, an exact number, places in a text, boxes on a picture or a short free text with a pattern. An answer that does not fit is refused, whoever gives it."},
		{Icon: "book", Title: "A guideline with versions", Text: "Words, examples and rules belong together and get a number. Every label knows the number it was given under. A change is a draft first, and somebody who did not write it puts it in force."},
		{Icon: "users", Title: "Four labellers side by side", Text: "Your rules go first. A classifier learns from your people. A language model is asked if you connect one. People do the rest, and everything the machines may not finish alone."},
		{Icon: "bolt", Title: "Labelling with the keyboard", Text: "Press a number and Enter, and the next item is there. On the phone the same page has large buttons. Two people never get the same item by accident."},
		{Icon: "chart", Title: "Agreement, honestly measured", Text: "Same answers, Cohen's kappa and Krippendorff's alpha, each with the number of items and its range. If there is too little to say something, the page says that."},
		{Icon: "help", Title: "Doubt goes to a person", Text: "When two people disagree, or one cannot tell, the item waits for a third person. The decision needs a reason, and the reasons show where the guideline has gaps."},
		{Icon: "shield", Title: "Checked answers stay hidden", Text: "Managers answer a random set of items. Those who label do not learn which ones. They are never used for training, for proposals or as an example in a request."},
		{Icon: "brain", Title: "Learning by proposal", Text: "Mistakes are grouped, and rules are proposed that would have prevented them. A proposal is tried on one half of the checked items and confirmed on the other. A person accepts it."},
		{Icon: "search", Title: "The most useful items first", Text: "Items the classifier is unsure about, rare ones and those unlike anything before come first. Each one says why it was chosen."},
		{Icon: "check", Title: "Only a part goes to people", Text: "Let machines finish what they are good at. A random share still goes to people, and from it comes an estimate of how often the machines are wrong."},
		{Icon: "card", Title: "Packages of work", Text: "Give somebody 200 items, a day and a pay per item. Another person approves. The amount is a record, and nothing is paid out."},
		{Icon: "share", Title: "Take everything along", Text: "CSV and JSON lines with origin and version for every label, a data sheet for the next user of the data, an API and signed messages to your own programs."},
	},
	FAQ: []platform.QA{
		{Q: "Do I need a language model?", A: "No. Rules, people and the built-in classifier work without one, on your own server. If you connect a model, it is asked only when no rule fits and the classifier is not sure, and only up to the budget of the project."},
		{Q: "What is the built-in classifier?", A: "A naive Bayes model over words and pairs of words. It works for projects with one or several labels on texts and begins after 20 labelled items. Its quality is measured on items it has not seen, and items that are nearly the same are never on both sides. It is simple. Where meaning depends on more than words, people or a language model will do better."},
		{Q: "What is the difference between kappa and alpha?", A: "Both ask how much more people agree than chance alone would explain. Cohen's kappa compares two people. Krippendorff's alpha works with any number of people, with gaps and with numbers. 1 is full agreement, 0 is what chance would give. The public calculator on this site shows both for your own table."},
		{Q: "Who sees the checked answers?", A: "Managers and owners. Editors who label see neither the answers nor which items are checked, and their own score against them is shown to managers only. Otherwise somebody could try answers until the score moves. Managers do not get checked items to label, because they know the answers."},
		{Q: "Can a text talk a model into a wrong label?", A: "It can mislead the model about its own label, as it could mislead a hurried person. It cannot choose a label that does not exist, change other items, the guideline or rights, or finish an item that was drawn for people. The error estimate counts such cases as mistakes."},
		{Q: "What happens to old labels when the guideline changes?", A: "They stay and keep their version. Items that are not finished are looked at again under the new version. A manager can open finished items again, all of them or only those with one label."},
		{Q: "Does it find duplicates?", A: "The same text or picture is stored once. Items that are nearly the same are put into one group. A group always stays on one side when the classifier is tested and when the checked set is divided. Very short texts are compared exactly only."},
		{Q: "Is it connected to Adala or HumanSignal?", A: "No. Vasculum is independent software for a similar need: labels from machines that improve against checked answers. It is not made or endorsed by HumanSignal, contains none of its code and does not run Adala agents."},
	},
	Plans: []platform.Plan{
		{Key: "free", Name: "Envelope", Blurb: "For a first set of data.", Limits: map[string]int64{"projects": 3, "items": 1000, "requests": 200, "seats": 3}, Perks: []string{"3 projects", "1,000 new items a month", "200 model requests a month", "3 seats"}},
		{Key: "team", Name: "Folder", Blurb: "For a team that labels every week.", Price: 3900, Limits: map[string]int64{"projects": 40, "items": 50000, "requests": 20000, "seats": 25}, Perks: []string{"40 projects", "50,000 new items a month", "20,000 model requests a month", "25 seats"}},
		{Key: "large", Name: "Cabinet", Blurb: "For large collections.", Price: 14900, Limits: map[string]int64{"projects": -1, "items": -1, "requests": -1, "seats": -1}, Perks: []string{"Unlimited projects", "Unlimited items", "Unlimited model requests", "Unlimited seats"}},
	},
	Nav: []platform.NavItem{
		{Href: "/app/label", Label: "Label", Icon: "check", Min: "editor"}, {Href: "/app/decide", Label: "Decide", Icon: "chat", Min: "manager"}, {Href: "/app/projects", Label: "Projects", Icon: "layers", Min: "viewer"}, {Href: "/app/packages", Label: "Packages", Icon: "folder", Min: "editor"}, {Href: "/app/people", Label: "People", Icon: "chart", Min: "editor"}, {Href: "/app/receivers", Label: "Receivers", Icon: "share", Min: "viewer"},
	},
	Metrics: map[string]string{"items": "new items", "requests": "model requests"},
	About: []string{
		"A vasculum is the tin box that botanists carried over the shoulder. What they found went into it, and at home every plant got a sheet with a small slip: the name, who determined it, and when.",
		"The interesting part comes later. Sometimes another botanist looks at the sheet decades afterwards and disagrees. Nobody crosses out the old name. They add a second slip. Whoever opens the folder today sees what the plant was thought to be, by whom, and in which order.",
		"Labelled data rarely gets that care. A column says “complaint”, and nobody can tell whether a person wrote it, a rule or a model, or what the word meant at the time. Vasculum keeps the slips. Machines may write them too, but they have to sign.",
	},
	DocsIntro: "Send items from your own programs, fetch their labels with origin and version, and receive a message when an item is finished.",
	Post: platform.Post{
		Title:   "Two people, fifty items, one honest number",
		Summary: "Before you label ten thousand items, let two people label the same fifty. What they disagree on is worth more than any model.",
		Body: `Most labelling projects begin with a list of labels and a deadline. Somebody writes “complaint, praise, question” on a page, three people start, and after two weeks there are nine thousand labels. Then someone asks whether they are any good.

There is a cheap way to know earlier. Take fifty items at random. Let two people label all of them, without talking to each other. It takes an hour.

First count how often they gave the same answer. Say it is 80 percent. That sounds fine, but it depends on the labels. If nine out of ten messages are complaints, two people who always press “complaint” agree all the time and have read nothing. That is why there are measures that take chance out: Cohen's kappa for two people, Krippendorff's alpha for any number of them. Zero means no better than chance. One means they always agree.

Do not trust the number alone. With fifty items its range is wide. A value of 0.70 can easily mean anything between 0.5 and 0.85. That is enough to see whether the guideline works at all. It is not enough to argue about the second decimal.

Then do the part that matters. Put the disagreements on the table and read them together, one by one. You will find that they are not spread evenly. Usually two or three questions cause most of them. Is “thank you, but the shower was cold” praise? Is “can you please fix the light” a question? Nobody was careless. The page simply did not say.

Write the answers into the guideline, each with an example. Give it a new number, so that you can tell old labels from new ones. Take fifty other items and do it again. The number will go up, and this time it means something.

Only now start with the rest. If a machine helps, hold it to the same fifty questions. And keep a few hundred items aside that nobody works with, so that a year from now you can still ask: are the labels any good?`,
	},
}
